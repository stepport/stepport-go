package postgresql

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cucumber/godog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/storage"
)

// Exercise the registered steps with the same wire adapter as the portable
// cases. Only the connection factory changes.
type resultProbe struct {
	resultsExtension
	open connect
}

func (p resultProbe) Register(r *stepport.Registry) error { return p.register(r, p.open) }

const (
	historyStep = `the PostgreSQL query "history" should return rows using "result.json"`
	captureStep = `I save the PostgreSQL result "history" field "$[0].amount" as "saved"`
	expectedRow = `{"amount":1250,"status":"AUTHORIZED"}`
	oneRow      = `{"bindings":["customer"],"order":"ordered","expected":[` + expectedRow + `]}`
)

func runResultSteps(t *testing.T, ctx context.Context, d Result, open connect, fixture, steps string, expectSnapshot bool) (context.Context, error) {
	t.Helper()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "stepport.yaml")
	if err := os.WriteFile(cfg, []byte("fixtures: "+dir+"\nassertions:\n  wait: {interval: 50ms}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "result.json"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	other := historyResult()
	other.Name = "other"
	legacy := historyResult().Query
	legacy.Name = "legacy"
	s := stepport.New(stepport.WithConfig(cfg))
	s.Use(resultProbe{NewResults(Reader{URL: readerURL, Queries: []Query{legacy}}, d, other).(resultsExtension), open})
	var seen context.Context
	var failure error
	var selectable bool
	runner := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			// Probe before suite teardown clears every snapshot. Check the
			// successful cases too so the probe cannot pass by always failing.
			sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
				selectable = storage.Capture(context.WithoutCancel(ctx), "postgresql", "history", "", "$", "probe") == nil
				return ctx, nil
			})
			s.Register(sc)
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				state, _ := stepport.FromContext(ctx)
				return ctx, state.Set("saved", "original")
			})
			sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
				seen, failure = ctx, err
				return ctx, nil
			})
		},
		Options: &godog.Options{
			Strict: true, Output: io.Discard, Format: "progress", DefaultContext: ctx,
			FeatureContents: []godog.Feature{{
				Name: "wait.feature", Contents: []byte("Feature: Results\n  Scenario: Observe\n    Then " + steps + "\n"),
			}},
		},
	}
	if status := runner.Run(); seen == nil || (status == 0) != (failure == nil) {
		t.Fatalf("unexpected suite status %d, failure %v", status, failure)
	}
	if selectable != expectSnapshot {
		t.Errorf("last history snapshot available before teardown = %t, want %t", selectable, expectSnapshot)
	}
	return seen, failure
}

func TestResultWait(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		attempts   int
		elapsed    time.Duration
	}{
		{"immediate", "", 1, 0},
		{"changed", "", 4, 150 * time.Millisecond},
		{"timeout", "mismatch at row 1 column status", 4, 175 * time.Millisecond},
		{"deadline", "missing rows", 2, 65 * time.Millisecond},
		{"cancel", "context canceled", 2, 65 * time.Millisecond},
		{"denied", "unavailable", 2, 50 * time.Millisecond},
		{"malformed", "invalid value", 2, 50 * time.Millisecond},
		{"truncated", "unavailable", 2, 50 * time.Millisecond},
		{"cleanup", "connection cleanup failed", 2, 50 * time.Millisecond},
		{"cleanup deadline", "deadline exceeded", 2, 175 * time.Millisecond},
		{"read budget", "timeout", 1, time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tc.name == "deadline" {
					var stop context.CancelFunc
					ctx, stop = context.WithTimeout(ctx, 65*time.Millisecond)
					defer stop()
				}
				start := time.Now()
				opened, closed := 0, 0
				private := errors.New("private connection and SQL")
				open := func(read context.Context) (connection, error) {
					opened++
					rows := wireResult()
					var denied, cleanup error
					if tc.name == "immediate" || (tc.name == "changed" && opened == 4) {
						rows.add("AUTHORIZED", "1250")
					} else if tc.name == "read budget" {
						rows.end = func() { <-read.Done() }
					} else if opened >= 2 {
						switch tc.name {
						case "changed":
							rows.add("DECLINED", "1250")
							if opened == 2 {
								rows.add("AUTHORIZED", "1250")
							}
						case "timeout":
							rows.add("private", "1250")
						case "cancel":
							rows.end = func() { time.Sleep(15 * time.Millisecond); cancel() }
						case "denied":
							denied = private
						case "malformed":
							rows.add("private", "not a number")
						case "truncated":
							rows.add("AUTHORIZED", "1250")
							rows.closeErr = private
						case "cleanup":
							cleanup = private
						case "cleanup deadline":
							rows.add("AUTHORIZED", "1250")
						}
					}
					return testConn{
						query: func(context.Context, string, ...any) (pgx.Rows, error) { return rows, denied },
						close: func(ctx context.Context) error {
							closed++
							if !rows.closed {
								t.Error("connection closed before rows")
							}
							if tc.name == "cleanup deadline" && opened == 2 {
								<-ctx.Done()
							}
							return cleanup
						},
					}, nil
				}
				duration := "175ms"
				if tc.name == "read budget" {
					duration = "3s"
				}
				steps := historyStep + ` within "` + duration + `"` + "\n    And " + captureStep
				after, err := runResultSteps(t, ctx, historyResult(), open, oneRow, steps, tc.want == "")
				if opened != tc.attempts || closed != opened || time.Since(start) != tc.elapsed {
					t.Fatalf("opened %d, closed %d in %s, failure %v", opened, closed, time.Since(start), err)
				}
				state, _ := stepport.FromContext(after)
				value, _ := state.Get("saved")
				if tc.want == "" {
					if err != nil || value != json.Number("1250") {
						t.Fatalf("expected the validated number, failure %v", err)
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") || value != "original" {
					t.Fatalf("expected a safe %q failure and no capture, got %v", tc.want, err)
				}
				if tc.name == "timeout" && (!strings.Contains(err.Error(), "175ms") || !strings.Contains(err.Error(), "4 checks")) {
					t.Fatal("missing timeout evidence")
				}
			})
		})
	}
}

func TestResultCaptureBoundaries(t *testing.T) {
	type outcome int
	const (
		captured outcome = iota
		unavailable
		rejected
	)
	const (
		unordered = `{"bindings":["customer"],"order":"unordered","expected":[` + expectedRow + `,` + expectedRow + `]}`
		and       = "\n    And "
	)
	for _, tc := range []struct {
		name, fixture, steps string
		reads, count         int
		want                 outcome
	}{
		{"single", oneRow, historyStep + and + captureStep, 1, 1, captured},
		{"single unordered", strings.Replace(oneRow, "ordered", "unordered", 1), historyStep + and + captureStep, 1, 1, captured},
		{"ordered", strings.Replace(unordered, "unordered", "ordered", 1), historyStep + and + strings.Replace(captureStep, "[0]", "[1]", 1), 1, 2, captured},
		{"unordered", unordered, historyStep + and + captureStep, 1, 2, unavailable},
		{"empty", strings.Replace(oneRow, expectedRow, "", 1), historyStep + and + captureStep, 1, 0, unavailable},
		{"missing", oneRow, historyStep + and + strings.Replace(captureStep, ".amount", ".private", 1), 1, 1, rejected},
		{"ambiguous", strings.Replace(unordered, "unordered", "ordered", 1), historyStep + and + strings.Replace(captureStep, "[0]", "[*]", 1), 1, 2, rejected},
		{"stale", oneRow, historyStep + and + strings.Replace(historyStep, "history", "other", 1) + and + captureStep, 2, 1, unavailable},
		{"invalid fixture", "{}", historyStep + ` within "3s"`, 0, 0, unavailable},
		{"invalid duration", oneRow, historyStep + and + historyStep + ` within "0s"`, 1, 1, unavailable},
		{"legacy", oneRow, historyStep + and + `the PostgreSQL query "legacy" should return one row using "missing.json"`, 1, 1, unavailable},
		{"new scenario", oneRow, historyStep + "\n  Scenario: Fresh\n    Then " + captureStep, 1, 1, unavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads := 0
			open := func(context.Context) (connection, error) {
				reads++
				rows := wireResult()
				for range tc.count {
					rows.add("AUTHORIZED", "1250")
				}
				return testConn{
					query: func(context.Context, string, ...any) (pgx.Rows, error) { return rows, nil },
					close: func(context.Context) error { return nil },
				}, nil
			}
			ctx, err := runResultSteps(t, t.Context(), historyResult(), open, tc.fixture, tc.steps, tc.want != unavailable)
			sc, _ := stepport.FromContext(ctx)
			v, _ := sc.Get("saved")
			if reads != tc.reads {
				t.Fatalf("expected %d reads, got %d", tc.reads, reads)
			}
			if tc.want == captured {
				if err != nil || v != json.Number("1250") {
					t.Fatalf("failed to save a precise number: %v", err)
				}
				return
			}
			if err == nil || strings.Contains(err.Error(), "private") || v != "original" {
				t.Fatalf("invalid capture changed an existing value or leaked data: %v", err)
			}
		})
	}
}

// The fixture compares equal but differs in scale and spelling. Only fields
// decoded from the actual row can satisfy these captures.
func TestCaptureWireValues(t *testing.T) {
	d := historyResult()
	d.Columns = map[string]Type{"status": JSONB, "amount": Numeric}
	reads := 0
	open := func(context.Context) (connection, error) {
		reads++
		rows := wireResult()
		rows.fields[0].DataTypeOID = pgtype.JSONBOID
		rows.fields[1].DataTypeOID = pgtype.NumericOID
		rows.add(`{"id":9007199254740993.0,"note":"${saved}","result":null}`, "1250.000")
		return testConn{
			query: func(context.Context, string, ...any) (pgx.Rows, error) { return rows, nil },
			close: func(context.Context) error {
				for _, raw := range rows.cells[0] {
					clear(raw)
				}
				return nil
			},
		}, nil
	}
	const fixture = `{"bindings":["customer"],"order":"ordered","expected":[{
		"amount":"1250","status":{"json":{"result":null,"note":"$${saved}","id":9007199254740993}}
	}]}`
	const steps = historyStep + `
    And I save the PostgreSQL result "history" field "$[0].amount" as "saved"
    And I save the PostgreSQL result "history" field "$[0].status.json.note" as "note"
    And I save the PostgreSQL result "history" field "$[0].status.json.id" as "id"
    And I save the PostgreSQL result "history" field "$[0].status.json.result" as "result"`
	ctx, err := runResultSteps(t, t.Context(), d, open, fixture, steps, true)
	if err != nil || reads != 1 {
		t.Fatalf("expected four captures from one read, got %d reads and %v", reads, err)
	}
	sc, _ := stepport.FromContext(ctx)
	for name, want := range map[string]any{
		"saved": json.Number("1250.000"), "note": "${saved}", "id": json.Number("9007199254740993.0"), "result": nil,
	} {
		if got, ok := sc.Get(name); !ok || got != want {
			t.Errorf("failed to preserve %s", name)
		}
	}
}
