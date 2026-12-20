package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/redact"
)

// Read the consumer's JSON, independently of the CLI's report struct.
func readFailure(t *testing.T, format string, args ...string) map[string]any {
	t.Helper()
	var out, diag strings.Builder
	code := run(append([]string{"run", "--details", "--format", format}, args...), &out, &diag)
	if strings.Contains(diag.String()+out.String(), "private-") {
		t.Fatal("failure disclosed an input or credential")
	}
	var fields map[string]any
	if code != 1 || json.Unmarshal([]byte(diag.String()), &fields) != nil || fields["hint"] == nil || fields["operation"] == nil {
		t.Fatalf("expected safe JSON and exit 1, got %d %q", code, diag.String())
	}
	if format == "junit" {
		cases := parseReport(t, out.String())
		if len(cases) == 0 || len(cases[0].Outcome) != 1 || cases[0].Outcome[0].Message != strings.TrimSpace(diag.String()) {
			t.Fatal("JUnit and stderr disagree")
		}
	} else if out.Len() != 0 {
		t.Fatal("unexpected output on failure")
	}
	return fields
}

func TestFailureCoordinates(t *testing.T) {
	calls := serveHealth(t, 503)
	path := filepath.Join(t.TempDir(), "a&b.feature")
	writeFile(t, path, `Feature: private-label
  Background:
    When I send an HTTP request to "health"
    Then the HTTP response status should be 201
  Scenario Outline: private-<value>
    Then the HTTP response status should be 201
    Examples:
      | value |
      | first |
      | next  |
`)
	for i, format := range []string{"text", "junit"} {
		f := readFailure(t, format, path)
		if calls.Load() != int64(i+1) || f["file"] != path || f["line"] != float64(4) || f["examples_row"] != float64(9) ||
			f["step"] != "httpclient.status" || f["category"] != "mismatch" || f["unit"] != "status" ||
			f["expected"] != float64(201) || f["actual"] != float64(503) {
			t.Fatalf("incorrect background failure or repeated request: %v", f)
		}
	}
}

func TestNamedStatusDetails(t *testing.T) {
	calls := serveHealth(t, http.StatusServiceUnavailable)
	path := filepath.Join(t.TempDir(), "named.feature")
	const request = `Feature: Status
  Scenario: Check a name
    Given I name the next HTTP request "private-name"
    When I send an HTTP request to "health"
`
	writeFile(t, path, request+"    Then the HTTP response status for \"private-other\" should be 503\n")
	missing := readFailure(t, "junit", path)
	if missing["category"] != "selection" || missing["actual"] != nil || calls.Load() != 1 {
		t.Fatal("missing name fell back to the active status or resent the request")
	}
	writeFile(t, path, request+"    Then the HTTP response status for \"private-name\" should be 201\n")
	mismatch := readFailure(t, "text", path)
	if mismatch["category"] != "mismatch" || mismatch["expected"] != float64(201) || mismatch["actual"] != float64(503) || calls.Load() != 2 {
		t.Fatal("incorrect status evidence or unexpected request")
	}
}

func TestFailureCategories(t *testing.T) {
	clearOverrides(t)
	t.Chdir(t.TempDir())
	writeFile(t, "stepport.yaml", "private-unknown: private-password")
	if f := readFailure(t, "junit"); f["category"] != "configuration" {
		t.Fatal(f)
	}
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Authorization", "Bearer private-secret")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("123"))
	}))
	defer server.Close()
	writeFile(t, "stepport.yaml", "httpclient:\n  baseURL: "+server.URL+"\n")
	const send = "When I send an HTTP request to \"GET /private-target\"\n    "
	for _, tc := range []struct {
		step, category, unit string
		hits                 int64
	}{
		{`Given private-unknown <tag>&`, "unknown_step", "", 0},
		{`When I send an HTTP request to "private-alias"`, "unresolved_reference", "", 0},
		{`When I send an HTTP request to "GET /${privateMissing}"`, "unresolved_reference", "", 0},
		{`When I select the HTTP response for "private-result"`, "selection", "", 0},
		{`Then the HTTP response status should be 201`, "selection", "", 0},
		{send + "Then the HTTP response body should be 1 bytes", "mismatch", "bytes", 1},
		{send + `Then the HTTP response time for "completion" should be at most "0s"`, "mismatch", "ns", 1},
		{send + `Then the HTTP response body should match "private-missing.json"`, "unresolved_reference", "", 1},
	} {
		hits.Store(0)
		writeFile(t, "bad.feature", "Feature: private-feature\n  Scenario: private-name\n    "+tc.step+"\n")
		f := readFailure(t, "junit", "bad.feature")
		if f["category"] != tc.category || hits.Load() != tc.hits {
			t.Errorf("%s: unexpected facts %v, hits %d", tc.category, f, hits.Load())
		}
		if tc.unit != "" && (f["unit"] != tc.unit || f["actual"] == nil || f["expected"] == nil) {
			t.Errorf("missing measurement %v", f)
		}
	}
	server.Close()
	writeFile(t, "bad.feature", "Feature: private-feature\n  Scenario: private-name\n    "+strings.TrimSpace(send)+"\n")
	if f := readFailure(t, "text", "bad.feature"); f["category"] != "transport" {
		t.Fatal(f)
	}
}

func TestNestedDiagnostic(t *testing.T) {
	const fake = "private-secret <failure> expected HTTP status 201, got 503\nAuthorization: private-cookie"
	for _, err := range []error{errors.New(fake), diagnostic.Compare(errors.New(fake), "bytes", "exactly", 0, 5)} {
		cause := redact.New(nil).Error(fmt.Errorf("private-context: %w", err))
		report := sourceStep{id: "httpclient.size"}.executionReport(errors.Join(errors.New(fake), cause))
		if strings.Contains(report.Error(), "private-") || strings.Contains(report.Error(), "503") || errors.Unwrap(cause) != nil {
			t.Fatal("raw cause leaked")
		}
		if (report.Comparison != nil) != (diagnostic.From(err).Comparison != nil) {
			t.Fatal("lost or fabricated evidence")
		}
	}
}

func TestPaymentFailureDetails(t *testing.T) {
	clearOverrides(t)
	data, err := os.ReadFile("../../spec/diagnostics.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Scenario, Step, CLICategory, CLIUnit string
		CLIOmitValues                        bool
		Expected, Actual, RequestsSent       int
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) != 3 {
		t.Fatal("invalid diagnostic cases")
	}
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method == "GET" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"amount":1250}`))
			return
		}
		http.Error(w, "private-body", http.StatusUnauthorized)
	}))
	defer server.Close()
	for _, key := range []string{"APP_URL", "CUSTOMER_URL", "BANK_URL"} {
		t.Setenv(key, server.URL)
	}
	t.Setenv("INVALID_TOKEN", "private-token")
	t.Setenv("PLAYGROUND_TOKEN", "private-default")
	t.Chdir("../../acceptance")
	for _, tc := range cases {
		hits.Store(0)
		args := []string{"--tags", "@" + tc.Scenario, "features/diagnostics.feature"}
		want := tc.RequestsSent
		if tc.Scenario == "P26" {
			// Isolate the same body difference without creating a payment or mocks.
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "wrong.json"), fmt.Sprintf(`{"amount":%d}`, tc.Expected))
			writeFile(t, filepath.Join(dir, "stepport.yaml"), fmt.Sprintf("fixtures: %q\nhttpclient:\n  baseURL: %s\n", dir, server.URL))
			writeFile(t, filepath.Join(dir, "body.feature"), "Feature: Body\n  Scenario: Compare\n    When I send an HTTP request to \"GET /test\"\n    Then the HTTP response body should match \"wrong.json\"\n")
			args = []string{"--config", filepath.Join(dir, "stepport.yaml"), filepath.Join(dir, "body.feature")}
			want = 1
		}
		f := readFailure(t, "junit", args...)
		if f["category"] != tc.CLICategory || f["step"] != tc.Step || hits.Load() != int64(want) {
			t.Fatalf("%s: %v, hits %d", tc.Scenario, f, hits.Load())
		}
		if tc.CLIOmitValues && (f["expected"] != nil || f["actual"] != nil) {
			t.Fatal("leaked body values")
		}
		if tc.CLIUnit != "" && (f["unit"] != tc.CLIUnit || f["expected"] != float64(tc.Expected) || f["actual"] != float64(tc.Actual)) {
			t.Fatal("status evidence lost")
		}
	}
}
