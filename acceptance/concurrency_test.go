//go:build acceptance

package acceptance_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"testing"
)

// Compare the actual charge and final payment independently of the response
// selection steps. Either contender may win. The suite itself is sequential.
func TestConcurrentPayments(t *testing.T) {
	suite := externalSuite(t, "stepport.yaml")
	customer, bank := os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL")
	before := snapshot(t, customer, bank)
	for _, tag := range []string{"@P74", "@P75", "@P76", "@P77"} {
		t.Run(tag, func(t *testing.T) {
			obs := observation{providers: []string{customer, bank}, before: before}
			if code, report := runScenario(t, suite, tag, &obs); code != 0 {
				t.Fatal(report)
			}
			if obs.customer == "" || obs.payment == "" || len(obs.calls[0]) != 1 || len(obs.calls[1]) != 1 {
				t.Fatal("expected one payment, one lookup and one bank call")
			}

			var payments []payment
			target := os.Getenv("APP_URL") + "/payments?customerId=" + url.QueryEscape(obs.customer)
			if err := get(target, os.Getenv("PLAYGROUND_TOKEN"), http.StatusOK, &payments); err != nil || len(payments) != 1 {
				t.Fatal("expected exactly one stored payment")
			}
			stored := payments[0]
			want := payment{ID: obs.payment, CustomerID: obs.customer, Status: "AUTHORIZED", Amount: 1250, Currency: "BRL"}
			if tag == "@P75" {
				// Derive the winning payload from the trace actually seen by
				// both dependencies, independently of the captured amount.
				lookup, charge := obs.calls[0][0].Request, obs.calls[1][0].Request
				trace := lookup.checkTrace(t, "")
				charge.checkTrace(t, trace)
				switch trace {
				case "standard":
				case "changed":
					want.Amount = 9999
				default:
					t.Fatal("unexpected winning trace")
				}
				var body payment
				amount, err := obs.capturedAmount.Int64()
				if lookup.Method != "GET" || lookup.URL != "/customers/"+obs.customer ||
					charge.Method != "POST" || charge.URL != "/authorizations" ||
					json.Unmarshal([]byte(charge.Body), &body) != nil || body.CustomerID != obs.customer ||
					body.Amount != want.Amount || body.Currency != want.Currency || err != nil || amount != want.Amount {
					t.Fatal("bank and winning request disagree")
				}
			} else {
				obs.checkCalls(t, tag)
			}
			switch tag {
			case "@P76":
				want.Status = "REFUNDED"
			case "@P77":
				if stored.Description != "North" && stored.Description != "South" {
					t.Fatal("winning change missing")
				}
				want.Description = stored.Description
			}
			if stored != want {
				t.Fatal("unexpected payment after concurrent requests")
			}
		})
	}
}
