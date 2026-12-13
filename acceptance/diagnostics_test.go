package acceptance_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cucumber/godog"
)

// Use an independent receiver to distinguish failing before a send from
// receiving a rejection. No real token or external service is needed.
func TestRequestDiagnostics(t *testing.T) {
	const marker = "REDACTION_TEST_TOKEN"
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
	for _, tc := range []struct {
		tag, step, detail string
		requests          int32
	}{
		{"@P25", "httpclient.sendFile", "requests/absent.json", 0},
		{"@P27", "httpclient.status", "expected HTTP status 201, got 401", 1},
	} {
		t.Run(tc.tag, func(t *testing.T) {
			calls.Store(0)
			var output bytes.Buffer
			status := godog.TestSuite{
				ScenarioInitializer: suite.Register,
				Options: &godog.Options{
					Tags: tc.tag, Paths: []string{"features/diagnostics.feature"}, Format: "progress",
					Output: &output, NoColors: true, Strict: true, Concurrency: 1, DefaultContext: t.Context(),
				},
			}.Run()
			report := output.String()
			if strings.Contains(report, marker) {
				t.Fatal("report included the synthetic credential")
			}
			if status == 0 || !strings.Contains(report, tc.step+":") || !strings.Contains(report, tc.detail) || calls.Load() != tc.requests {
				t.Fatalf("unexpected failure or request count (%d): %s", calls.Load(), report)
			}
		})
	}
}
