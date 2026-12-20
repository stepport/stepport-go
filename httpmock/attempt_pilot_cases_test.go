package httpmock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

// Both alternatives see the same recorded calls. Count logical reads here,
// independently of the number of mappings installed by a specific provider.
type pilotJournal struct {
	testJournal
	events []recordedAttempt
	reads  int
}

// The real adapter must reject an incomplete journal even when the visible
// rows alone would pass. Invalid tables must not touch the provider at all.
func TestAttemptPilotWire(t *testing.T) {
	const header = "      | attempt | status | service min | service max | gap min | gap max |\n"
	const valid = header + "      | 1 | 503 | 1ms | 1ms | | |\n"
	const mapping = "00000000-0000-4000-8000-000000000001"
	journal := fullJournal(`{"id":"00000000-0000-4000-8000-000000000002","wasMatched":true,
      "stubMapping":{"id":"` + mapping + `"},"request":{"method":"GET","url":"/PRIVATE","loggedDate":1},
      "timing":{"totalTime":1},"response":{"status":503}}`)
	for _, tc := range []struct {
		name, table, want string
		reads             []string
	}{
		{"valid", valid, "", []string{journal}},
		{"lost event", valid, "complete attempt journal unavailable", []string{strings.Replace(journal, `"total":1`, `"total":2`, 1)}},
		{"empty", header, "at least one attempt", nil},
		{"unknown heading", strings.Replace(valid, "gap min", "gap", 1), "expected attempt, status", nil},
		{"missing columns", "      | attempt | status |\n      | 1 | 503 |\n", "expected six columns", nil},
		{"bad final row", valid + "      | 2 | 503 | | | 5ms | 4ms |\n", "row 2: gap max", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := journalServer(t, tc.reads...)
			t.Setenv("MOCK_URL", string(server))
			s := suite(t, settings)
			s.Use(pilotAttempts{})
			var report bytes.Buffer
			feature := "Feature: Count reads\n  Scenario: Observe\n    Then the HTTP mock \"lookup\" should have these completed attempts\n" + tc.table
			code := godog.TestSuite{
				ScenarioInitializer: func(sc *godog.ScenarioContext) {
					s.Register(sc)
					sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
						ctx.Value(activeKey{}).(activeMocks)["lookup"] = wireStub{server: server, ids: []string{mapping}}
						return ctx, nil
					})
				},
				Options: &godog.Options{Strict: true, Format: "progress", NoColors: true, Output: &report,
					FeatureContents: []godog.Feature{{Name: "attempts.feature", Contents: []byte(feature)}}},
			}.Run()
			if (code == 0) != (tc.want == "") || !strings.Contains(report.String(), tc.want) || strings.Contains(report.String(), "PRIVATE") {
				t.Fatalf("expected %q, exit %d: %s", tc.want, code, report.String())
			}
		})
	}
}

func (j *pilotJournal) attempts(context.Context, activation) ([]recordedAttempt, []recordedAttempt, error) {
	j.reads++
	return slices.Clone(j.events), nil, j.err
}

func (j *pilotJournal) calls(context.Context) ([]recordedRequest, error) {
	j.reads++
	return make([]recordedRequest, len(j.events)), j.err
}

// Exercise the stable handlers, including the separate immediate count.
// Stop at the first failure as a feature would.
func (j *pilotJournal) individual(ctx context.Context, rows []pilotAttemptRow) error {
	ctx = context.WithValue(ctx, activeKey{}, activeMocks{"probe": j})
	if err := checkCount(ctx, stepport.Arguments{Values: []string{"probe"}}, len(rows)); err != nil {
		return err
	}
	for _, row := range rows {
		for i, check := range []attemptCheck{attemptStatus, serviceMinimum, serviceMaximum, spacingMinimum, spacingMaximum} {
			if row[i+1] == "" {
				continue
			}
			if err := check.check(ctx, stepport.Arguments{Values: []string{"probe", row[0], row[i+1]}}); err != nil {
				return err
			}
		}
	}
	return nil
}

func TestAttemptPilotCases(t *testing.T) {
	data, err := os.ReadFile("../spec/pilots/attempts.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Columns pilotAttemptRow
		Tables  map[string][]pilotAttemptRow
		Cases   []struct {
			Name, Table, Error string
			Calls              []struct {
				Start            int64
				Service          *int64
				Status, Position int
			}
		}
		Invalid []struct {
			Name, Error string
			Rows        []pilotAttemptRow
		}
	}
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	if spec.Columns != pilotAttemptHeader() || len(spec.Cases) == 0 || len(spec.Invalid) == 0 {
		t.Fatal("incomplete comparison cases")
	}
	for _, tc := range spec.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			rows := spec.Tables[tc.Table]
			j := &pilotJournal{}
			if tc.Calls == nil {
				j.err = errors.New("PRIVATE disabled journal")
			}
			for _, call := range tc.Calls {
				a := recordedAttempt{start: call.Start, status: call.Status, position: call.Position, length: len(rows)}
				if call.Service != nil {
					a.timed = true
					a.end = a.start + *call.Service
				}
				if !a.timed || a.status == 0 {
					a.responseErr = errors.New("PRIVATE response unavailable")
				}
				j.events = append(j.events, a)
			}
			baseline := j.individual(t.Context(), rows)
			if baseline == nil {
				expected := map[string]int{"recovery": 7, "exhaustion": 3, "repeated": 5}[tc.Table]
				if j.reads != expected {
					t.Fatalf("individual checks read %d times", j.reads)
				}
			}
			j.reads = 0
			original := slices.Clone(j.events)
			got := pilotAttemptCheck(t.Context(), j, rows)
			if j.reads != 1 || !reflect.DeepEqual(original, j.events) {
				t.Fatal("expected one read and no journal mutation")
			}
			if (baseline == nil) != (tc.Error == "") || (got == nil) != (tc.Error == "") ||
				got != nil && (!strings.Contains(got.Error(), tc.Error) || strings.Contains(got.Error(), "PRIVATE")) {
				t.Fatalf("individual %v, pilot %v, expected %q", baseline, got, tc.Error)
			}
		})
	}
	for _, tc := range spec.Invalid {
		t.Run(tc.Name, func(t *testing.T) {
			j := &pilotJournal{}
			err := pilotAttemptCheck(t.Context(), j, tc.Rows)
			if j.reads != 0 || err == nil || !strings.Contains(err.Error(), tc.Error) || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatalf("unexpected validation: %v, reads %d", err, j.reads)
			}
		})
	}
}
