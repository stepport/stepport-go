package httpmock

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

type capturePilotEvent struct {
	Mapping string
	Status  int
	Request json.RawMessage
}

type capturePilotResult struct {
	Reads   int
	Failure string
	Saved   []any
}

type capturePilotCase struct {
	Name, Pair      string
	Events, Next    []string
	ChangeAfter     int
	Replace         map[string]string
	Original, Pilot capturePilotResult
}

// Replay WireMock evidence independently of route matching. A sequence uses
// two mappings. Count actual GETs, including each filtered mapping read.
func capturePilotRun(t *testing.T, events map[string]capturePilotEvent, tc capturePilotCase, steps string, want capturePilotResult, pilot bool) {
	t.Helper()
	ids := map[string]string{"first": wireID(), "second": wireID(), "probe": wireID()}
	// Keep the original event ID when a later snapshot appends a duplicate.
	type occurrence struct {
		name  string
		index int
	}
	keys := make(map[occurrence]string)
	snapshot := func(names []string) map[string]string {
		group := make(map[string][]string)
		for i, name := range names {
			e, ok := events[name]
			if !ok {
				t.Fatalf("unknown event %s", name)
			}
			key := occurrence{name, i}
			if keys[key] == "" {
				keys[key] = wireID()
			}
			id := ids[e.Mapping]
			if e.Mapping != "" && id == "" {
				t.Fatalf("unknown mapping %s", e.Mapping)
			}
			data, err := json.Marshal(map[string]any{
				"id": keys[key], "wasMatched": id != "", "stubMapping": map[string]string{"id": id},
				"request": e.Request, "timing": map[string]int{"totalTime": 100}, "response": map[string]int{"status": e.Status},
			})
			if err != nil {
				t.Fatal(err)
			}
			group[""] = append(group[""], string(data))
			if id != "" {
				group[id] = append(group[id], string(data))
			}
		}
		result := make(map[string]string)
		for _, id := range []string{"", ids["first"], ids["second"], ids["probe"]} {
			result[id] = fullJournal(group[id]...)
		}
		return result
	}
	initial, next := snapshot(tc.Events), snapshot(tc.Next)
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/__admin/requests" {
			t.Error("inspection performed an unexpected HTTP operation")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		current := initial
		if int(reads.Add(1)) > max(tc.ChangeAfter, 1) && tc.Next != nil {
			current = next
		}
		writeAdminResponse(t, w, current[r.URL.Query().Get("matchingStub")])
	}))
	defer srv.Close()
	for _, name := range []string{
		"APP_URL", "CUSTOMER_URL", "BANK_URL", "STEPPORT_HTTPCLIENT__BASEURL",
		"STEPPORT_HTTPMOCK__PROVIDERS__CUSTOMER__URL", "STEPPORT_HTTPMOCK__PROVIDERS__BANK__URL",
	} {
		t.Setenv(name, srv.URL)
	}
	t.Setenv("PLAYGROUND_TOKEN", "local")
	server := wiremock(srv.URL)
	s := capturePilotSuite()
	var state *stepport.Scenario
	var report bytes.Buffer
	before := []any{"prior", "prior"}
	prior := map[string]any{"channel": "prior", "amount": "prior"}
	feature := "Feature: Inspect completed calls\n  Scenario: Compare\n" + steps + "\n"
	code := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			s.Register(sc)
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				active := ctx.Value(activeKey{}).(activeMocks)
				active["probe"] = wireStub{server: server, ids: []string{ids["probe"]}}
				active["customer-recovers"] = wireStub{server: server, ids: []string{ids["second"], ids["first"]}}
				state, _ = stepport.FromContext(ctx)
				for key, value := range map[string]any{"customerId": "customer", "traceId": "trace", "capturedChannel": before[0], "selectedAmount": before[1], "selection": prior} {
					if err := state.Set(key, value); err != nil {
						return ctx, err
					}
				}
				return ctx, nil
			})
		},
		Options: &godog.Options{
			Strict: true, Format: "progress", NoColors: true, Output: &report,
			FeatureContents: []godog.Feature{{Name: "capture.feature", Contents: []byte(feature)}},
		},
	}.Run()
	out := report.String()
	if state == nil || (code == 0) != (want.Failure == "") || !strings.Contains(out, want.Failure) || strings.Contains(out, "PRIVATE") {
		t.Fatalf("exit %d, expected %q: %s", code, want.Failure, out)
	}
	if got := int(reads.Load()); got != want.Reads {
		t.Errorf("read the journal %d times, want %d", got, want.Reads)
	}
	if want.Saved != nil {
		if pilot {
			prior = map[string]any{"channel": want.Saved[0], "amount": want.Saved[1]}
		} else {
			before = want.Saved
		}
	}
	for key, expected := range map[string]any{"selection": prior, "capturedChannel": before[0], "selectedAmount": before[1]} {
		if actual, ok := state.Get(key); !ok || !reflect.DeepEqual(actual, expected) {
			t.Errorf("wrong value or type for %s", key)
		}
	}
}

func TestCapturePilot(t *testing.T) {
	data, err := os.ReadFile("../spec/pilots/captures.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Events map[string]capturePilotEvent
		Cases  []capturePilotCase
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	d.UseNumber()
	if err := d.Decode(&spec); err != nil {
		t.Fatal(err)
	}
	t.Chdir("../acceptance")
	for _, tc := range spec.Cases {
		for _, v := range []struct {
			name string
			want capturePilotResult
		}{{"original", tc.Original}, {"pilot", tc.Pilot}} {
			t.Run(tc.Name+"/"+v.name, func(t *testing.T) {
				steps := capturePilotBlock(t, tc.Pair+" "+v.name)
				for old, replacement := range tc.Replace {
					steps = strings.ReplaceAll(steps, old, replacement)
				}
				capturePilotRun(t, spec.Events, tc, steps, v.want, v.name == "pilot")
			})
		}
	}
	// One numbered request can match while the set fails the same fixture.
	// A singular check must reject two calls even if both match.
	t.Run("only one", func(t *testing.T) {
		steps := "    Then the HTTP mock \"customer-recovers\" request should match \"requests/customer-lookup.yaml\""
		capturePilotRun(t, spec.Events, capturePilotCase{Events: []string{"ok", "retry"}}, steps, capturePilotResult{Failure: "expected one request, got 2", Reads: 2}, false)
	})
	t.Run("first versus every", func(t *testing.T) {
		steps := "    Then the HTTP mock \"customer-recovers\" attempt 1 request should match \"requests/customer-lookup.yaml\"\n" +
			"    And every request to HTTP mock \"customer-recovers\" should match \"requests/customer-lookup.yaml\""
		capturePilotRun(t, spec.Events, capturePilotCase{Events: []string{"path", "retry"}}, steps, capturePilotResult{Failure: "1 of 2 requests matched", Reads: 3}, false)
	})
	// An unmatched route falls outside the named mock.
	for _, failure := range []struct{ step, want string }{
		{"should have received no requests", "expected 0 requests, got 1"},
		{"should have no unmatched requests", "expected 0 unmatched requests, got 1"},
	} {
		t.Run(failure.step, func(t *testing.T) {
			tc := capturePilotCase{Next: []string{"unmatched"}}
			steps := "    Given I start observing HTTP provider \"bank\"\n" +
				"    Then the HTTP mock \"probe\" should not have been called\n" +
				"    And the HTTP provider \"bank\" " + failure.step
			capturePilotRun(t, spec.Events, tc, steps, capturePilotResult{Failure: failure.want, Reads: 3}, false)
		})
	}
}
