//go:build acceptance

package acceptance_test

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"
)

// Run the notification scenarios only on a Playground configured for delivery.
// Read all three journals so that even a call served by a different mapping
// (or a request with a wrong method or path) is visible to the oracle.
func TestNotifications(t *testing.T) {
	notification := os.Getenv("NOTIFICATION_URL")
	if notification == "" {
		t.Skip("set NOTIFICATION_URL and enable Playground notifications for @needs-notifications")
	}
	suite := externalSuite(t, "notifications.yaml")
	providers := []string{os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL"), notification}
	for _, base := range providers {
		seedProbe(t, base)
	}
	before := snapshot(t, providers...)
	for _, tag := range []string{"@P14", "@P15", "@P39", "@P42"} {
		t.Run(tag, func(t *testing.T) {
			observed := observation{providers: providers, before: before}
			if status, report := runScenario(t, suite, tag, &observed); status != 0 {
				t.Fatal(report)
			}
			if observed.customer == "" {
				t.Fatal("missing customerId")
			}
			// Time the final exact count or silence check.
			// Setup, preceding steps, journal inspection and cleanup are excluded.
			if observed.stepStarted.IsZero() || observed.finalStepDuration < 2*time.Second {
				t.Error("final notification check ended before the full 2s window")
			}
			observed.checkCalls(t, tag)
			checkStoredPayment(t, tag, observed.payment, observed.customer)
			calls := observed.calls[2]
			if tag != "@P14" {
				if len(calls) != 0 || observed.payment != "" {
					t.Error("a rejected payment triggered notification traffic or inherited a payment ID")
				}
				return
			}
			if observed.trace == "" {
				t.Fatal("missing original correlation ID")
			}
			if len(calls) != 1 {
				t.Fatalf("expected one notification, got %d", len(calls))
			}
			call := calls[0]
			if call.StubMapping.ID == "" || before[notification+"/__admin/mappings/"+call.StubMapping.ID] ||
				call.ResponseDefinition.Status != http.StatusNoContent {
				t.Error("the active notification mapping did not serve the call")
			}
			req := call.Request
			if req.Method != http.MethodPost || req.URL != "/notifications" || req.header("Content-Type") != "application/json" {
				t.Error("unexpected notification method, path or media type")
			}
			req.checkTrace(t, observed.trace)
			var body map[string]string
			if err := json.Unmarshal([]byte(req.Body), &body); err != nil || len(body) != 1 || body["paymentId"] != observed.payment {
				t.Error("notification must contain only the saved payment ID")
			}
		})
	}
}
