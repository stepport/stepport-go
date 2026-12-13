package acceptance_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cucumber/godog"
)

type diagnostic struct {
	Scenario, Step, Error, Path string
	Expected, Actual            int
	RequestsSent                int32
	Environment                 map[string]string
	ForbiddenInOutput           []string
}

func expectedDiagnostic(t *testing.T, tag string) diagnostic {
	t.Helper()
	data, err := os.ReadFile("../spec/diagnostics.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []diagnostic
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, d := range cases {
		if "@"+d.Scenario == tag {
			return d
		}
	}
	t.Fatalf("missing diagnostic for %s", tag)
	return diagnostic{}
}

// Reject leaks before any failure can print the Godog report.
func checkReport(t *testing.T, report string, forbidden ...string) {
	t.Helper()
	for _, secret := range append(forbidden, os.Getenv("PLAYGROUND_TOKEN")) {
		if secret != "" && strings.Contains(report, secret) {
			t.Fatal("report included a credential")
		}
	}
}

// Compare the Godog report directly with the portable contract.
func (d diagnostic) check(t *testing.T, status int, report string) {
	t.Helper()
	var detail string
	switch d.Error {
	case "missing_fixture":
		detail = fmt.Sprintf("open fixture %q", d.Path)
	case "status_mismatch":
		detail = fmt.Sprintf("expected HTTP status %d, got %d", d.Expected, d.Actual)
	case "value_mismatch":
		detail = fmt.Sprintf("%s: expected %d, got %d", d.Path, d.Expected, d.Actual)
	default:
		t.Fatalf("unknown expected failure %q", d.Error)
	}
	if status == 0 || !strings.Contains(report, d.Step+": "+detail) || strings.Contains(report, "cleanup:") {
		t.Fatalf("expected %s at %s, got %s", d.Error, d.Step, report)
	}
}

// Use an independent receiver to distinguish failing before a send from
// receiving a rejection. No real token or external service is needed.
func TestRequestDiagnostics(t *testing.T) {
	missing, rejected := expectedDiagnostic(t, "@P25"), expectedDiagnostic(t, "@P27")
	marker := rejected.Environment["INVALID_TOKEN"]
	if marker == "" || !slices.Contains(rejected.ForbiddenInOutput, marker) {
		t.Fatal("the invalid credential must be forbidden in diagnostic output")
	}
	missing.ForbiddenInOutput = append(missing.ForbiddenInOutput, marker)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/payments" || r.Header.Get("Authorization") != "Bearer "+marker {
			t.Error("expected exactly the synthetic credentials from the Data Table")
		}
		http.Error(w, marker, http.StatusUnauthorized)
	}))
	defer server.Close()
	for _, key := range []string{"APP_URL", "CUSTOMER_URL", "BANK_URL"} {
		t.Setenv(key, server.URL)
	}
	// Local configuration overrides take precedence over APP_URL.
	t.Setenv("STEPPORT_HTTPCLIENT__BASEURL", server.URL)
	t.Setenv("PLAYGROUND_TOKEN", "synthetic-default")
	t.Setenv("INVALID_TOKEN", marker)
	suite := paymentSuite()
	if err := suite.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []diagnostic{missing, rejected} {
		tag := "@" + want.Scenario
		t.Run(tag, func(t *testing.T) {
			calls.Store(0)
			var output bytes.Buffer
			status := godog.TestSuite{
				ScenarioInitializer: suite.Register,
				Options: &godog.Options{
					Tags: tag, Paths: []string{"features/diagnostics.feature"}, Format: "progress",
					Output: &output, NoColors: true, Strict: true, Concurrency: 1, DefaultContext: t.Context(),
				},
			}.Run()
			report := output.String()
			checkReport(t, report, rejected.ForbiddenInOutput...)
			want.check(t, status, report)
			if calls.Load() != want.RequestsSent {
				t.Fatalf("expected %d requests, got %d", want.RequestsSent, calls.Load())
			}
		})
	}
}
