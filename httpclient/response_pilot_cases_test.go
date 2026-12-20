package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpmock"
)

const responsePilotRoot = "testdata/pilot"

// The progress formatter includes the original step and fixture path.
// Collect the step error through Godog instead and discard its transcript.
func observeResponseFailure(s *godog.ScenarioContext, failure *string) {
	s.StepContext().After(func(ctx context.Context, _ *godog.Step, _ godog.StepResultStatus, cause error) (context.Context, error) {
		if cause != nil && *failure == "" {
			*failure = cause.Error()
		}
		return ctx, nil
	})
}

func runResponseExamples(t *testing.T, suite *stepport.Suite, root, tags string, expected int) {
	t.Helper()
	suite.Use(responsePilot{root})
	var failure string
	checked := 0
	runner := godog.TestSuite{
		ScenarioInitializer: func(s *godog.ScenarioContext) {
			suite.Register(s)
			observeResponseFailure(s, &failure)
			s.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
				if n := len(History(ctx)); n != 1 {
					t.Errorf("expected one exchange, got %d", n)
				}
				checked++
				return ctx, nil
			})
		},
		Options: &godog.Options{Strict: true, NoColors: true, DefaultContext: t.Context(), Output: io.Discard, Format: "progress",
			Paths: []string{filepath.Join(root, "responses.feature")}, Tags: tags},
	}
	if runner.Run() != 0 || checked != expected {
		if !strings.HasPrefix(failure, "responsepilot.") {
			failure = "check the scenario setup and individual assertions"
		}
		t.Fatalf("checked %d of %d scenarios: %s", checked, expected, failure)
	}
}

func TestResponsePilotReceipts(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		switch r.URL.Path {
		case "/test/receipt/fixed":
			writeResponse(t, w, "PAID")
		case "/test/receipt/streamed":
			writeResponse(t, w, "PA")
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error(err)
			}
			writeResponse(t, w, "ID")
		case "/test/receipt/empty":
			w.WriteHeader(200)
		default:
			t.Error("unexpected receipt")
		}
	}))
	defer server.Close()
	cfg := filepath.Join(t.TempDir(), "stepport.yaml")
	if err := os.WriteFile(cfg, []byte("httpclient:\n  baseURL: "+server.URL+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	suite := stepport.New(stepport.WithConfig(cfg))
	suite.Use(New())
	runResponseExamples(t, suite, responsePilotRoot, "@receipt", 3)
	if calls.Load() != 3 {
		t.Fatalf("got %d receipt requests", calls.Load())
	}
}

func TestResponsePilotLive(t *testing.T) {
	if os.Getenv("STEPPORT_PILOTS") != "1" {
		t.Skip("requires a disposable payment stack")
	}
	t.Chdir("../acceptance")
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(New(), httpmock.New())
	runResponseExamples(t, suite, "../httpclient/"+responsePilotRoot, "", 4)
}

// Replay only the observations. Each check receives a fresh scenario with
// the same selected response, a more recent decoy and pre-existing values.
func checkResponseExample(t *testing.T, suite *stepport.Suite, observed response, step, failure string) {
	t.Helper()
	var actual string
	var ctx context.Context
	values := map[string]any{"amount": json.Number("1250"), "note": nil, "ok": false, "customerId": "customer"}
	setup := func(c context.Context, _ *godog.Scenario) (context.Context, error) {
		ctx = c
		st := ctx.Value(stateKey{}).(*state)
		selected := observed
		selected.header = observed.header.Clone()
		selected.body = bytes.Clone(observed.body)
		st.record("selected", "GET", "", selected)
		st.record("later", "GET", "", response{status: 404})
		sc, _ := stepport.FromContext(ctx)
		for key, value := range values {
			if err := sc.Set(key, value); err != nil {
				return ctx, err
			}
		}
		return ctx, nil
	}
	feature := "Feature: Selected response\nScenario: Compare\nWhen I select the HTTP response for \"selected\"\nThen " + step + "\n"
	runner := godog.TestSuite{
		ScenarioInitializer: func(s *godog.ScenarioContext) {
			suite.Register(s)
			observeResponseFailure(s, &actual)
			s.Before(setup)
		},
		Options: &godog.Options{Strict: true, NoColors: true, DefaultContext: t.Context(), Format: "progress", Output: io.Discard,
			FeatureContents: []godog.Feature{{Name: "comparison.feature", Contents: []byte(feature)}}},
	}
	result := runner.Run()
	if ctx == nil || (result == 0) != (failure == "") || !strings.Contains(actual, failure) || strings.Contains(actual, "PRIVATE") {
		t.Fatalf("expected %q, got unexpected result or unsafe diagnostic (status %d)", failure, result)
	}
	st := ctx.Value(stateKey{}).(*state)
	if len(History(ctx)) != 2 || !reflect.DeepEqual(st.last, observed) || !reflect.DeepEqual(st.named["selected"], observed) {
		t.Fatal("assertion changed the response or history")
	}
	sc, _ := stepport.FromContext(ctx)
	for key, value := range values {
		if got, ok := sc.Get(key); !ok || got != value {
			t.Errorf("assertion changed saved %s", key)
		}
	}
}

func TestResponsePilotCases(t *testing.T) {
	var cases []struct {
		Name, Body, Step, Failure string
		Status, ElapsedMs         int
		ContentType               []string
		Rows                      [][]string
	}
	data, err := os.ReadFile("../spec/pilots/response.json")
	if err != nil || json.Unmarshal(data, &cases) != nil || len(cases) == 0 {
		t.Fatal("invalid response pilot cases")
	}
	suite := stepport.New()
	suite.Use(New(), responsePilot{responsePilotRoot})
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			if tc.Status == 0 {
				tc.Status = 200
			}
			if tc.ContentType == nil {
				tc.ContentType = []string{"application/json"}
			}
			observed := response{
				status: tc.Status, body: []byte(tc.Body),
				header: http.Header{"Content-Type": tc.ContentType}, elapsed: time.Duration(tc.ElapsedMs) * time.Millisecond,
			}
			table := "the selected response should satisfy\n  | property | comparison | expected |\n"
			for _, row := range tc.Rows {
				table += "  | " + strings.Join(row, " | ") + " |\n"
			}
			var original, grouped string
			if tc.Failure != "" {
				def, err := suite.Match(tc.Step)
				if err != nil {
					t.Fatal("unrecognized comparison step")
				}
				original, grouped = def.ID+":", "table row 1: "+tc.Failure
			}
			checkResponseExample(t, suite, observed, tc.Step, original)
			checkResponseExample(t, suite, observed, table, grouped)
		})
	}
}

func TestResponsePilotBodyCoverage(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "stepport.yaml")
	if err := os.WriteFile(cfg, []byte("fixtures: ../acceptance/fixtures\n"), 0600); err != nil {
		t.Fatal(err)
	}
	suite := stepport.New(stepport.WithConfig(cfg))
	suite.Use(New(), responsePilot{responsePilotRoot})
	feature, err := os.ReadFile(filepath.Join(responsePilotRoot, "responses.feature"))
	if err != nil {
		t.Fatal(err)
	}
	_, segment, ok := strings.Cut(strings.ReplaceAll(string(feature), "\r\n", "\n"), "    Then ")
	checks, _, found := strings.Cut(segment, "    And the HTTP response body should match")
	if !ok || !found || !strings.Contains(checks, "the selected response should satisfy") {
		t.Fatal("missing payment checks")
	}
	const body = `{"id":"3216c290-9f8d-46cd-a925-84e44d806e6f","customerId":"customer","amount":1250,"currency":"BRL","status":"AUTHORIZED"}`
	for _, currency := range []string{"BRL", "USD"} {
		observed := response{status: 201, header: http.Header{"Content-Type": {"application/json"}}, body: []byte(strings.Replace(body, "BRL", currency, 1))}
		// Both property lists overlook a currency change of the same length.
		checkResponseExample(t, suite, observed, checks, "")
		want := ""
		if currency == "USD" {
			want = "$.currency"
		}
		checkResponseExample(t, suite, observed, `the HTTP response body should match "responses/payment-created.json"`, want)
	}
}

func TestResponsePilotFiles(t *testing.T) {
	suite := stepport.New()
	suite.Use(New(), responsePilot{responsePilotRoot})
	receipt := response{
		status: 200, header: http.Header{"Content-Type": {"text/plain; charset=utf-8"}}, body: []byte("PAID"),
	}
	const fromFile = `the selected response should satisfy "receipt.json"`
	checkResponseExample(t, suite, receipt, fromFile, "")
	checkResponseExample(t, suite, receipt, fromFile+`
  | property | comparison | expected |
  | status   | exactly    | 404      |`, "a response file cannot take an inline argument")
	checkResponseExample(t, suite, receipt, fromFile+`
  """json
  {PRIVATE
  """`, "a response file cannot take an inline argument")
	checkResponseExample(t, suite, receipt, `the selected response should satisfy "../PRIVATE.json"`, "invalid response expectation path")
	checkResponseExample(t, suite, receipt, `the selected response should satisfy "PRIVATE.json"`, "cannot load response expectation")
	checkResponseExample(t, suite, receipt, `the selected response should satisfy`, "expected a response table")
	checkResponseExample(t, suite, receipt, `the selected response should satisfy
  """
  PRIVATE
  """`, "expected a response table")
	for _, tc := range []struct {
		change func(*response)
		want   string
	}{
		{func(r *response) { r.status = 201 }, "file row 1: status mismatch"},
		{func(r *response) { r.header = nil }, "file row 2: header requires one value"},
		{func(r *response) { r.body = []byte("PRIVATE") }, "file row 3: bytes mismatch"},
		{func(r *response) { r.elapsed = 2*time.Second + time.Nanosecond }, "file row 4: completion mismatch"},
	} {
		variant := receipt
		tc.change(&variant)
		checkResponseExample(t, suite, variant, fromFile, tc.want)
	}
	checkResponseExample(t, suite, receipt, `the selected response should satisfy
  | property | comparison | expected |
  | status   | exactly    | 500      |
  | bytes    | exactly    | 4ms      |`, "table row 2 is invalid")
	for _, literal := range []string{`1e4097`, `{"v":[1e-4097]}`, strings.Repeat("9", 4097)} {
		checkResponseExample(t, suite, receipt, `the selected response should satisfy
  | property | comparison | expected |
  | status   | exactly    | 500      |
  | field $  | exactly    | `+literal+` |`, "table row 2 is invalid")
	}
	checkResponseExample(t, suite, response{status: 200, body: []byte(`{"v":[1e4096]}`)}, `the selected response should satisfy
  | property | comparison | expected       |
  | field $  | exactly    | {"v":[1e4096]} |`, "")
	ctx := context.WithValue(t.Context(), stateKey{}, &state{})
	if err := checkPilotFile(ctx, responsePilotRoot, "receipt.json"); err == nil || err.Error() != "no selected HTTP response" {
		t.Fatalf("unexpected selection diagnostic: %v", err)
	}
	for _, name := range []string{"../pilot/receipt.json", "/tmp/PRIVATE.json", "https://example.test/PRIVATE.json", `C:\PRIVATE.json`, "receipt.txt"} {
		if err := checkPilotFile(ctx, responsePilotRoot, name); err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Error("unsafe reference or diagnostic")
		}
	}
	root := t.TempDir()
	const file = "expectation.json"
	reject := func(document, want string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, file), []byte(document), 0600); err != nil {
			t.Fatal(err)
		}
		if err := checkPilotFile(ctx, root, file); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatalf("expected a safe diagnostic containing %q", want)
		}
	}
	reject(`[["status","exactly","200"]] PRIVATE`, "cannot load")
	reject(`{}`, "requires")
	reject(`[]`, "requires")
	for _, row := range []string{
		`null`, `["status","exactly"]`, `["status","exactly",null]`, `["status","exactly","99"]`, `["status","at most","200"]`,
		`["bytes","exactly","4ms"]`, `["bytes","over","4"]`, `["bytes","exactly","-1"]`, `["completion","at most","2"]`,
		`["completion","exactly","2s"]`, `["header bad name","exactly","x"]`, `["field $..x","exactly","null"]`,
		`["field $.x","exactly","PRIVATE"]`, `["field $.x","at least","1"]`, `["PRIVATE","exactly","1"]`,
		`["field $.x","exactly","1e4097"]`, `["field $.x","exactly","[1e-4097]"]`,
	} {
		// An invalid final row must win even if the status would fail.
		reject(fmt.Sprintf(`[["status","exactly","500"],%s]`, row), "file row 2 is invalid")
	}
}
