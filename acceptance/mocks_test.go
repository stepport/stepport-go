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
	suite := paymentSuite()
	if err := suite.Validate(); err != nil {
		t.Fatal(err)
	}
	customer, bank := os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL")
	seedProbe(t, bank)
	observed := observation{
		providers: []string{customer, bank},
		before:    snapshot(t, customer, bank),
	}
	if status, report := runScenario(t, suite, inlineMockTag, &observed); status != 0 {
		t.Fatal(report)
	}
	if len(observed.calls[0]) != 0 || len(observed.calls[1]) != 1 {
		t.Fatal("expected only one call to the bank")
	}
	call := observed.calls[1][0]
	if call.StubMapping.ID == "" || observed.before[bank+"/__admin/mappings/"+call.StubMapping.ID] ||
		call.ResponseDefinition.Status != 201 {
		t.Error("expected the new bank mock to serve the request")
	}
	r := call.Request
	if observed.customer == "" || r.Method != "POST" || r.URL != "/probe/"+observed.customer+"?tag=payment&tag=trial" {
		t.Error("unexpected probe method, path or query order")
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
	if observed.capturedAmount != "1250" {
		t.Error("expected the captured request amount to remain a number")
	}
}
