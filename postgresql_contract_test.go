package stepport

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stepport/stepport-go/internal/cataloguetest"
)

type postgresReadCase struct {
	Name, Error, Outcome string
	Rows                 []map[string]any
}

// Cross-check the portable examples with the HTTP and PostgreSQL fixtures offline.
func TestPostgreSQLContract(t *testing.T) {
	var contract struct {
		cataloguetest.Contract
		IdempotencyKey string
		Request        map[string]any
		Responses      []struct {
			Status   int
			Location string
			Body     map[string]any
		}
		BankCalls       int
		PostBankFailure struct {
			Code                         string
			Statuses                     []int
			BankCalls, InsertAttempts    int
			RowsAfterRollback            []int
			RowsAfterLostAcknowledgement []int
		}
		Read struct {
			Name      string
			Bindings  []string
			TimeoutMs int
			Expected  map[string]any
		}
		Cases []postgresReadCase
	}
	readVectors(t, "postgresql.json", &contract)
	if err := contract.Validate("postgresql"); err != nil {
		t.Fatal(err)
	}
	if contract.Step.ID != "postgresql.row" {
		t.Fatal("the primary PostgreSQL operation must remain postgresql.row")
	}
	sc := newScenario(time.Now, nil)
	sc.fixtures = "acceptance/fixtures"
	customer, ok := contract.Request["customerId"].(string)
	if !ok || customer == contract.IdempotencyKey {
		t.Fatal("use separate UUIDs for the customer and key")
	}
	for _, value := range []string{customer, contract.IdempotencyKey} {
		if err := sc.Match("#{uuid}", value, MatchOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := sc.Set("customerId", customer); err != nil {
		t.Fatal(err)
	}
	if err := sc.MatchFixture("requests/payment.json", contract.Request); err != nil {
		t.Fatal(err)
	}
	if len(contract.Responses) != 2 || contract.BankCalls != 1 ||
		!reflect.DeepEqual(contract.Responses[0], contract.Responses[1]) {
		t.Fatal("creation and replay must have identical results and one bank call")
	}
	first := contract.Responses[0]
	if err := sc.MatchFixture("responses/payment-created.json", first.Body); err != nil {
		t.Fatal(err)
	}
	id, ok := first.Body["id"].(string)
	if !ok || first.Status != 201 || first.Location != "/payments/"+id {
		t.Fatal("expected 201 with the payment location")
	}
	failure := contract.PostBankFailure
	if failure.Code != "PAYMENT_STORAGE_UNAVAILABLE" || !slices.Equal(failure.Statuses, []int{503, 503}) ||
		failure.BankCalls != 1 || failure.InsertAttempts != 1 ||
		!slices.Equal(failure.RowsAfterRollback, []int{0}) || !slices.Equal(failure.RowsAfterLostAcknowledgement, []int{0, 1}) {
		t.Fatal("a failed commit must not cause another charge or insert")
	}

	// Only the payment ID comes from the response.
	want := map[string]any{
		"id": id, "customerId": customer, "amount": json.Number("1250"),
		"currency": "BRL", "status": "AUTHORIZED",
	}
	read := contract.Read
	if read.Name != "paymentByCustomer" || !slices.Equal(read.Bindings, []string{customer}) ||
		read.TimeoutMs != 1000 || !reflect.DeepEqual(read.Expected, want) {
		t.Fatal("expected a bounded read scoped only by customer with an independent expectation")
	}
	if err := sc.Set("paymentId", id); err != nil {
		t.Fatal(err)
	}
	loaded, err := sc.Load("postgresql/payment.json")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded.Value, map[string]any{"bindings": []any{customer}, "expected": want}) {
		t.Fatal("PostgreSQL fixture differs from the portable read")
	}
	seen := make(map[string]bool)
	for _, tc := range contract.Cases {
		seen[tc.Outcome] = true
		t.Run(tc.Name, func(t *testing.T) {
			if outcome := tc.expectedOutcome(t, want); tc.Outcome != outcome {
				t.Errorf("expected outcome %q, got %q", outcome, tc.Outcome)
			}
		})
	}
	for _, required := range []string{"match", "missing", "duplicate", "mismatch", "unavailable", "timeout", "cancelled"} {
		if !seen[required] {
			t.Errorf("no example covers %q", required)
		}
	}
}

func (tc postgresReadCase) expectedOutcome(t *testing.T, want map[string]any) string {
	t.Helper()
	// A partial result must not hide a failed read.
	switch tc.Error {
	case "connection", "stream":
		return "unavailable"
	case "deadline":
		return "timeout"
	case "cancellation":
		return "cancelled"
	case "":
		if tc.Rows == nil {
			t.Fatal("missing observation")
		}
	default:
		t.Fatal("unknown read failure")
	}
	switch len(tc.Rows) {
	case 0:
		return "missing"
	case 1:
		if reflect.DeepEqual(tc.Rows[0], want) {
			return "match"
		}
		return "mismatch"
	case 2:
		first, second := tc.Rows[0], tc.Rows[1]
		if !reflect.DeepEqual(first, want) {
			first, second = second, first
		}
		otherID, ok := second["id"].(string)
		if !reflect.DeepEqual(first, want) || !ok || otherID == want["id"] || second["customerId"] != want["customerId"] {
			t.Fatal("duplicate example needs the expected payment and another for the same customer")
		}
		return "duplicate"
	default:
		t.Fatal("the scoped query returns at most two rows")
		return ""
	}
}
