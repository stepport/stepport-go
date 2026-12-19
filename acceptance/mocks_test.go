//go:build acceptance

package acceptance_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

const inlineMockTag = "@P29"

// P29 contacts the bank directly. Check the original journal independently
// of the request representation exposed by the mock steps.
func TestInlineMock(t *testing.T) {
	t.Run(inlineMockTag, checkInlineMock)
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
	if len(observed.calls[0]) != 0 || len(observed.calls[1]) != 2 {
		t.Fatal("expected two calls to the bank and none to the customer service")
	}
	paths := map[string]bool{
		"/probe/" + observed.customer + "?tag=payment&tag=trial": true,
		"/probe/" + observed.customer + "?tag=other&tag=trial":   true,
	}
	for _, call := range observed.calls[1] {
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
