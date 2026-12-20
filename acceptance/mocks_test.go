//go:build acceptance

package acceptance_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

const inlineMockTag = "@P29"

// P29 contacts the bank directly. Check the original journal independently
// of the request representation exposed by the mock steps.
func TestInlineMock(t *testing.T) {
	t.Run(inlineMockTag, checkInlineMock)
	t.Run("@P43", func(t *testing.T) {
		suite := externalSuite(t, "stepport.yaml")
		customer, bank := os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL")
		observed := observation{providers: []string{customer, bank}, before: snapshot(t, customer, bank)}
		if status, report := runScenario(t, suite, "@P43", &observed); status != 0 {
			t.Fatal(report)
		}
		if len(observed.calls[0]) != 0 || len(observed.calls[1]) != 1 {
			t.Fatal("expected a single bank probe")
		}
		call := observed.calls[1][0]
		if call.Request.Method != "GET" || !strings.HasPrefix(call.Request.URL, "/split/") ||
			call.Request.header("Authorization") != "" || call.Request.header("Accept-Encoding") != "" ||
			call.Response.Status != 200 || call.Response.Body != "PAID" {
			t.Fatal("unexpected split receipt probe")
		}
	})
}

func checkInlineMock(t *testing.T) {
	suite := externalSuite(t, "stepport.yaml")
	customer, bank := os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL")
	seedProbe(t, bank)
	observed := observation{
		providers: []string{customer, bank},
		before:    snapshot(t, customer, bank),
	}
	if status, report := runScenario(t, suite, inlineMockTag, &observed); status != 0 {
		t.Fatal(report)
	}
	if len(observed.calls[0]) != 0 || len(observed.calls[1]) != 3 {
		t.Fatal("expected two probes and a receipt on the bank and no customer calls")
	}
	// The test sent both probes synchronously before asking for the receipt.
	// Check the raw reverse-chronological journal independently of timings.
	receipt := observed.calls[1][0]
	if receipt.Request.Method != "GET" || receipt.Request.URL != "/receipts/"+observed.customer || receipt.Response.Status != 204 {
		t.Fatal("expected the receipt as the last request")
	}
	for key := range receipt.Request.Headers {
		if strings.EqualFold(key, "Authorization") {
			t.Fatal("Playground credentials reached the receipt endpoint")
		}
	}
	paths := map[string]bool{
		"/probe/" + observed.customer + "?tag=payment&tag=trial": true,
		"/probe/" + observed.customer + "?tag=other&tag=trial":   true,
	}
	for _, call := range observed.calls[1][1:] {
		if call.StubMapping.ID == receipt.StubMapping.ID || call.Response.Status != 201 {
			t.Error("expected a recorded probe reply on a separate route")
		}
		if !paths[call.Request.URL] {
			t.Fatal("unexpected or repeated probe path or query order")
		}
		delete(paths, call.Request.URL)
		checkProbe(t, observed, bank, call)
	}
	if observed.capturedAmount != "1250" || observed.selectedAmount != "1250" || observed.capturedChannel != "mobile" {
		t.Error("expected the original and selected numeric amounts and the selected channel")
	}
}

func checkProbe(t *testing.T, observed observation, bank string, call event) {
	t.Helper()
	if call.StubMapping.ID == "" || observed.before[bank+"/__admin/mappings/"+call.StubMapping.ID] ||
		call.ResponseDefinition.Status != 201 {
		t.Error("expected the new bank mock to serve the request")
	}
	r := call.Request
	// Count the original ASCII text independently of the Base64 capture.
	if n := len(r.Body); n != 67 {
		t.Errorf("expected 67 bytes in the probe, got %d", n)
	}
	if observed.customer == "" || r.Method != "POST" {
		t.Error("unexpected probe method or missing customer")
	}
	if r.header("X-Channel") != "mobile" || r.header("Cookie") != "locale=pt-BR" || r.header("Content-Type") != "application/json" {
		t.Error("missing or incorrect probe headers")
	}
	for key := range r.Headers {
		if strings.EqualFold(key, "Authorization") {
			t.Error("Playground credentials reached the bank")
		}
	}
	var body struct {
		CustomerID string
		Amount     int64
	}
	if err := json.Unmarshal([]byte(r.Body), &body); err != nil || body.CustomerID != observed.customer || body.Amount != 1250 {
		t.Error("unexpected probe body")
	}
}

// WireMock can report totalTime=0 for a delayed series of writes. Exercise
// the real provider and ensure even a failed timing step releases its data.
func TestDribbleCleanupOnFailure(t *testing.T) {
	suite := externalSuite(t, "stepport.yaml")
	bank := os.Getenv("BANK_URL")
	seedProbe(t, bank)
	before := snapshot(t, bank)
	const feature = `Feature: Reject unreliable provider evidence
  Scenario: Do not treat a scheduled write as completed
    Given I generate a UUID as "probeId"
    And the HTTP mock "paced" is enabled with definition
      """yaml
      provider: bank
      request: {method: GET, path: "/split/${probeId}"}
      response: {status: 200, bodyText: PAID, dribble: {chunks: 2, duration: 20ms}}
      """
    When I send an HTTP request to "GET ${env.BANK_URL}/split/${probeId}"
    Then the HTTP response status should be 200
    And the HTTP mock "paced" attempt 1 service time should be at most "1s"
`
	var report bytes.Buffer
	runner := godog.TestSuite{
		ScenarioInitializer: suite.Register,
		Options: &godog.Options{
			FeatureContents: []godog.Feature{{Name: "dribble.feature", Contents: []byte(feature)}},
			DefaultContext:  t.Context(), Strict: true, Concurrency: 1, Format: "progress", NoColors: true, Output: &report,
		},
	}
	code := runner.Run()
	checkReport(t, report.String())
	if code == 0 || !strings.Contains(report.String(), "provider timing unavailable") {
		t.Errorf("expected unavailable timing for the dribbled reply: %s", report.String())
	}
	if !maps.Equal(before, snapshot(t, bank)) {
		t.Error("failed check changed unrelated mappings or left records behind")
	}
}
