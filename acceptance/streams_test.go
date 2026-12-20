//go:build acceptance

package acceptance_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

func TestHTTPStreams(t *testing.T) {
	suite := externalSuite(t, "stepport.yaml")
	customer, bank := os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL")
	before := snapshot(t, customer, bank)
	for _, tag := range []string{"@P49", "@P50", "@P51", "@P52", "@P53", "@P54"} {
		t.Run(tag, func(t *testing.T) {
			observed := observation{providers: []string{customer, bank}, before: before}
			code, report := runScenario(t, suite, tag, &observed)
			if code != 0 {
				t.Fatal(report)
			}
			if tag == "@P49" || tag == "@P50" {
				// Inspect the actual journals and payment store after the
				// stream ends, including after the Last-Event-ID reconnect.
				if observed.customer == "" {
					t.Fatal("missing customerId")
				}
				observed.checkCalls(t, tag)
				checkStoredPayment(t, tag, observed.payment, observed.customer)
				if tag == "@P50" {
					// Ask the service independently whether the last asserted
					// ID is terminal. No further authorisation or stream is needed.
					res := getStream(t, "/test/progress/"+url.PathEscape(observed.customer), observed.customer+"-3")
					defer func() { _ = res.Body.Close() }()
					if res.StatusCode != http.StatusNoContent {
						t.Errorf("expected 204 when resuming after the terminal payment event, got %d", res.StatusCode)
					}
				}
			} else if len(observed.calls[0])+len(observed.calls[1]) != 0 {
				t.Error("export made an outgoing dependency call")
			}
		})
	}
}

func getStream(t *testing.T, path, lastID string) *http.Response {
	t.Helper()
	client := http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, os.Getenv("APP_URL")+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("PLAYGROUND_TOKEN"))
	req.Header.Set("X-Correlation-ID", "check-stream")
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestInterruptedExport(t *testing.T) {
	suite := externalSuite(t, "stepport.yaml")
	const feature = `Feature: Reject a truncated export
  Scenario: The final record has no closing brace
    Given I generate a UUID as "scope"
    When I open HTTP stream "export" to "GET /test/exports/${scope}?format=ndjson&malformed=true"
      | name   | value  |
      | format | ndjson |
    And I read the next NDJSON record from HTTP stream "export"
    And I read the next NDJSON record from HTTP stream "export"
    And I read the next NDJSON record from HTTP stream "export"
`
	var report bytes.Buffer
	runner := godog.TestSuite{
		ScenarioInitializer: suite.Register,
		Options: &godog.Options{
			FeatureContents: []godog.Feature{{Name: "interrupted.feature", Contents: []byte(feature)}},
			DefaultContext:  t.Context(), Strict: true, Concurrency: 1, Format: "progress", NoColors: true, Output: &report,
		},
	}
	code := runner.Run()
	checkReport(t, report.String())
	if code == 0 || !strings.Contains(report.String(), "HTTP stream record 3: invalid record JSON") || strings.Contains(report.String(), "pay-3") {
		t.Errorf("expected a redacted diagnostic for the third record: %s", report.String())
	}

	// Read a fresh export independently, checking IDs generated from the
	// one-based sequence and the count advertised only after EOF.
	res := getStream(t, "/test/exports/"+rand.Text()+"?format=ndjson", "")
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != 200 || res.Trailer.Get("X-Record-Count") != "" {
		t.Fatal("unexpected export headers")
	}
	rows := json.NewDecoder(io.LimitReader(res.Body, 4096))
	var row struct{ ID string }
	for i := 1; i <= 3; i++ {
		if err := rows.Decode(&row); err != nil || row.ID != fmt.Sprintf("pay-%d", i) {
			t.Fatalf("unexpected export record %d", i)
		}
	}
	if rows.Decode(&row) != io.EOF || res.Trailer.Get("X-Record-Count") != "3" {
		t.Fatal("missing completion or count after third record")
	}
}
