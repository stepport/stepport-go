package httpclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
)

// Run one assertion per scenario. A failed spelling cannot skip its alternative.
// Select an earlier reply to catch accidental reads from the latest exchange.
func compareResponseStep(t *testing.T, s *stepport.Suite, observed response, step string) error {
	t.Helper()
	feature := "Feature: Compare\n  Scenario: Check\n    Then the HTTP response " + step + "\n"
	var st *state
	var failure error
	var checked int
	initialize := func(sc *godog.ScenarioContext) {
		s.Register(sc)
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			st = ctx.Value(stateKey{}).(*state)
			if observed.status == 0 {
				return ctx, nil
			}
			st.record("chosen", "GET", "", observed)
			st.record("newer", "GET", "", response{status: 200, body: []byte("decoy"), elapsed: time.Second})
			return ctx, selectResponse(ctx, stepport.Arguments{Values: []string{"chosen"}})
		})
		sc.StepContext().After(func(ctx context.Context, _ *godog.Step, _ godog.StepResultStatus, cause error) (context.Context, error) {
			checked++
			failure = cause
			return ctx, nil
		})
	}
	code := godog.TestSuite{
		ScenarioInitializer: initialize,
		Options: &godog.Options{Strict: true, Format: "progress", Output: io.Discard,
			FeatureContents: []godog.Feature{{Name: "compare.feature", Contents: []byte(feature)}}},
	}.Run()
	if st == nil || checked != 1 || (code == 0) != (failure == nil) {
		t.Fatal("expected exactly one assertion and a matching exit status")
	}
	if observed.status == 0 {
		if st.last.status != 0 || len(st.exchanges) != 0 {
			t.Error("created a result")
		}
	} else if !reflect.DeepEqual(st.last, observed) || len(st.exchanges) != 2 {
		t.Error("changed selection or sent another request")
	}
	return failure
}

func TestHTTPResponseEquivalence(t *testing.T) {
	var spec struct {
		Response []struct {
			Name, Body, Limit               string
			Status                          int
			ElapsedNS                       int64
			Table                           bool
			Empty, Zero, Within, Completion string
		}
	}
	data, err := os.ReadFile("../spec/http-equivalence.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	if len(spec.Response) == 0 {
		t.Fatal("missing response cases")
	}
	s := stepport.New()
	s.Use(New())
	for _, tc := range spec.Response {
		observed := response{status: tc.Status, body: []byte(tc.Body), elapsed: time.Duration(tc.ElapsedNS)}
		limit, err := time.ParseDuration(tc.Limit)
		if err != nil {
			t.Fatal("invalid matrix duration")
		}
		size := diagnostic.Comparison{Unit: "bytes", Relation: "exactly", Actual: int64(len(tc.Body))}
		elapsed := diagnostic.Comparison{Unit: "ns", Relation: "at most", Expected: int64(limit), Actual: tc.ElapsedNS}
		for _, check := range []struct {
			step, want string
			comparison diagnostic.Comparison
		}{
			{"body should be empty", tc.Empty, diagnostic.Comparison{}},
			{"body should be 0 bytes", tc.Zero, size},
			{fmt.Sprintf("time should be within %q", tc.Limit), tc.Within, elapsed},
			{fmt.Sprintf(`time for "completion" should be at most %q`, tc.Limit), tc.Completion, elapsed},
		} {
			t.Run(tc.Name+"/"+check.step, func(t *testing.T) {
				step := check.step
				if tc.Table {
					step += "\n      | extra |"
				}
				err := compareResponseStep(t, s, observed, step)
				facts := diagnostic.From(err)
				got := string(facts.Category)
				if err == nil {
					got = "pass"
				} else if got == "" {
					got = "step" // CLI runtime fallback
				}
				if got != check.want {
					t.Fatalf("expected %s, got %s", check.want, got)
				}
				if err != nil && strings.Contains(err.Error(), "PRIVATE") {
					t.Error("response content in error")
				}
				if got == "mismatch" && (facts.Comparison == nil || *facts.Comparison != check.comparison) {
					t.Error("incorrect comparison evidence")
				}
			})
		}
	}
}

// A timeout and a decoded download leave separate evidence. Neither supplies
// an empty ordinary response, a completion timestamp or an encoded byte count.
func TestHTTPResultEquivalence(t *testing.T) {
	state := &state{attempt: &attempt{kind: "timeout", elapsed: time.Millisecond},
		download: &download{status: 200, decoded: downloadStats{size: 0}}}
	ctx := context.WithValue(t.Context(), stateKey{}, state)
	args := func(values ...string) stepport.Arguments { return stepport.Arguments{Values: values} }
	for _, tc := range []struct {
		name     string
		err      error
		category diagnostic.Category
	}{
		{"timeout at limit", checkAttemptElapsed(ctx, args("1ms")), ""},
		{"no completed response", checkElapsed(ctx, args("1ms")), diagnostic.Selection},
		{"no completion time", maximum.checkTime(ctx, args("completion", "1ms")), diagnostic.Selection},
		{"decoded zero", checkDownloadSize(ctx, args("decoded", "0")), ""},
		{"no encoded sample", checkDownloadSize(ctx, args("encoded", "0")), diagnostic.Unavailable},
		{"no ordinary response", checkEmpty(ctx, args()), diagnostic.Selection},
		{"no ordinary size", exact.checkSize(ctx, args("0")), diagnostic.Selection},
	} {
		if (tc.err == nil) != (tc.category == "") || diagnostic.From(tc.err).Category != tc.category {
			t.Errorf("%s: %v", tc.name, tc.err)
		}
	}
}
