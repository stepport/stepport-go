package stepport

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stepport/stepport-go/internal/cataloguetest"
)

type redisRead struct {
	Name, Key, ExpectedValue         string
	BeforeCreateMs, TTLMs, TimeoutMs int64
}

type redisObservation struct {
	Value              json.RawMessage
	NowMs, ExpiresAtMs int64
	Error              string
}

type redisExchange struct {
	RequestTrace, ResponseTrace string
	Status                      int
	Location                    string
	Body                        map[string]any
	Observation                 redisObservation
}

// Check the Redis contract against the existing payment fixtures offline.
func TestRedisContract(t *testing.T) {
	var contract struct {
		cataloguetest.Contract
		RunID, IdempotencyKey                   string
		Request                                 map[string]any
		Read                                    redisRead
		Exchanges                               []redisExchange
		CustomerCalls, BankCalls, WriteAttempts int
		Conflict                                struct {
			Amount, Status int
			Code, Value    string
			ExpiresAtMs    int64
		}
		AfterExpiry struct {
			Status    int
			PaymentID string
			redisObservation
		}
		PostBankFailure struct {
			Statuses                        []int
			Code                            string
			BankCalls, WriteAttempts        int
			EntriesAfterRejectedWrite       []int
			EntriesAfterLostAcknowledgement []int
		}
		Cases []struct {
			Name, Outcome string
			OnCreate      bool
			redisObservation
		}
	}
	readVectors(t, "redis.json", &contract)
	if err := contract.Validate("redis"); err != nil {
		t.Fatal(err)
	}
	if contract.Step.ID != "redis.record" {
		t.Fatal("the primary Redis operation must remain redis.record")
	}
	if len(contract.Exchanges) != 2 || contract.CustomerCalls != 1 || contract.BankCalls != 1 || contract.WriteAttempts != 1 {
		t.Fatal("creation and replay require one lookup, one authorisation and one Redis write attempt")
	}
	create, replay := contract.Exchanges[0], contract.Exchanges[1]
	sc := newScenario(time.Now, nil)
	sc.fixtures = "acceptance/fixtures"
	customer, _ := contract.Request["customerId"].(string)
	id, _ := create.Body["id"].(string)
	ids := []string{contract.RunID, contract.IdempotencyKey, customer, id, create.RequestTrace, replay.RequestTrace}
	for i, value := range ids {
		if err := sc.Match("#{uuid}", value, MatchOptions{}); err != nil || strings.ToLower(value) != value || slices.Contains(ids[:i], value) {
			t.Fatal("use distinct lowercase UUIDs for the run, key, customer, payment and traces")
		}
	}
	if err := sc.Set("customerId", customer); err != nil {
		t.Fatal(err)
	}
	if err := sc.MatchFixture("requests/payment.json", contract.Request); err != nil {
		t.Fatal(err)
	}
	if err := sc.MatchFixture("responses/payment-created.json", create.Body); err != nil {
		t.Fatal(err)
	}
	// The fixture matcher permits 1250.0, but the service decodes integer centavos.
	if contract.Request["amount"] != json.Number("1250") || create.Body["amount"] != json.Number("1250") {
		t.Fatal("the payment must use 1250 integer centavos")
	}
	if !reflect.DeepEqual(create.Body, replay.Body) {
		t.Fatal("replay must return the original payment")
	}
	for _, exchange := range contract.Exchanges {
		if exchange.Status != 201 || exchange.Location != "/payments/"+id || exchange.ResponseTrace != exchange.RequestTrace {
			t.Fatal("expected 201, the original location and the current request trace")
		}
	}

	// Only the value comes from the response. Derive the key from the test inputs.
	read := contract.Read
	key := fmt.Sprintf("playground:%s:idempotency:%x", contract.RunID, sha256.Sum256([]byte(contract.IdempotencyKey)))
	if read.Name != "paymentReplay" || read.Key != key || read.ExpectedValue != id || read.TTLMs != 60000 || read.TimeoutMs != 1000 {
		t.Fatal("expected a scoped payment ID, fixed one-minute lifetime and one-second read budget")
	}
	first, second := create.Observation, replay.Observation
	if read.BeforeCreateMs <= 0 || second.NowMs < first.NowMs ||
		read.outcome(first, 0) != "match" || read.outcome(second, first.ExpiresAtMs) != "match" {
		t.Fatal("creation must set the full TTL and replay must preserve the live value and absolute expiry")
	}

	conflict := contract.Conflict
	if conflict.Amount != 9999 || conflict.Status != 409 || conflict.Code != "IDEMPOTENCY_CONFLICT" ||
		conflict.Value != id || conflict.ExpiresAtMs != first.ExpiresAtMs {
		t.Fatal("the P09 conflict must leave the original entry intact")
	}
	late := contract.AfterExpiry
	if late.NowMs <= first.ExpiresAtMs || late.Status != 201 || late.PaymentID != id ||
		read.outcome(late.redisObservation, first.ExpiresAtMs) != "missing" {
		t.Fatal("expiry must not release the in-memory reservation or recreate the entry")
	}
	failure := contract.PostBankFailure
	if failure.Code != "PAYMENT_STORAGE_UNAVAILABLE" || !slices.Equal(failure.Statuses, []int{503, 503}) ||
		failure.BankCalls != 1 || failure.WriteAttempts != 1 || !slices.Equal(failure.EntriesAfterRejectedWrite, []int{0}) ||
		!slices.Equal(failure.EntriesAfterLostAcknowledgement, []int{0, 1}) {
		t.Fatal("a failed or uncertain write must not cause a second charge or write")
	}

	names := make(map[string]bool)
	seen := make(map[string]bool)
	for _, tc := range contract.Cases {
		if tc.Name == "" || names[tc.Name] {
			t.Fatal("Redis cases must have distinct names")
		}
		names[tc.Name] = true
		expiry := first.ExpiresAtMs
		switch {
		case tc.OnCreate:
			expiry = 0
			seen["creation "+tc.Outcome] = true
		case tc.Error != "":
			seen[tc.Error] = true
		default:
			seen[tc.Outcome] = true
		}
		t.Run(tc.Name, func(t *testing.T) {
			if tc.Error == "stream" {
				var partial string
				if json.Unmarshal(tc.Value, &partial) != nil || partial != id {
					t.Fatal("the interrupted read must include the matching value")
				}
			}
			if got := read.outcome(tc.redisObservation, expiry); got == "" || got != tc.Outcome {
				t.Errorf("want %q, got %q", tc.Outcome, got)
			}
		})
	}
	for _, required := range []string{"creation match", "creation invalidTTL", "match", "missing", "wrongType",
		"mismatch", "persistent", "expired", "invalidTTL", "changedExpiry", "unavailable",
		"connection", "stream", "deadline", "cancellation"} {
		if !seen[required] {
			t.Errorf("no example covers %q", required)
		}
	}
}

// A zero baseline denotes the first read. Discard partial results on failure.
func (r redisRead) outcome(o redisObservation, originalExpiry int64) string {
	switch o.Error {
	case "deadline":
		return "timeout"
	case "cancellation":
		return "cancelled"
	case "connection", "stream":
		return "unavailable"
	case "wrongType":
		return "wrongType"
	case "":
	default:
		return ""
	}
	// GET null means absence. An omitted GET result is an incomplete response.
	var value *string
	if json.Unmarshal(o.Value, &value) != nil {
		return "unavailable"
	}
	switch {
	case o.NowMs < r.BeforeCreateMs:
		return "unavailable"
	case value == nil && o.ExpiresAtMs == -2:
		return "missing"
	case value == nil || o.ExpiresAtMs < -1 || o.ExpiresAtMs == 0:
		return "unavailable"
	case *value != r.ExpectedValue:
		return "mismatch"
	case o.ExpiresAtMs == -1:
		return "persistent"
	case o.ExpiresAtMs <= o.NowMs:
		return "expired"
	case o.ExpiresAtMs-o.NowMs > r.TTLMs || (originalExpiry == 0 && o.ExpiresAtMs-r.BeforeCreateMs < r.TTLMs):
		return "invalidTTL"
	case originalExpiry != 0 && o.ExpiresAtMs != originalExpiry:
		return "changedExpiry"
	default:
		return "match"
	}
}
