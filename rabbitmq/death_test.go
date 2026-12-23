package rabbitmq

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/fixture"
)

func TestDeathHistory(t *testing.T) {
	data, err := os.ReadFile("../spec/rabbitmq-death.json")
	if err != nil {
		t.Fatal(err)
	}
	want, err := fixture.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name             string
		edit             func(amqp.Table) any
		match, malformed bool
	}{
		{"after unrelated entries", func(e amqp.Table) any {
			return []any{
				amqp.Table{"queue": "elsewhere", "reason": "rejected", "exchange": "other", "routing-keys": []any{"key"}, "count": int64(3)},
				amqp.Table{"queue": "stock.reserve", "reason": "expired", "exchange": "", "routing-keys": []any{""}, "count": int64(2)}, e}
		}, true, false},
		{"absent", func(amqp.Table) any { return nil }, false, false},
		{"another queue", func(e amqp.Table) any { e["queue"] = "other"; return []any{e} }, false, false},
		{"wrong reason", func(e amqp.Table) any { e["reason"] = "expired"; return []any{e} }, false, false},
		{"wrong count", func(e amqp.Table) any { e["count"] = int64(9007199254740992); return []any{e} }, false, false},
		{"wrong exchange", func(e amqp.Table) any { e["exchange"] = "warehouse.dead"; return []any{e} }, false, false},
		{"wrong key", func(e amqp.Table) any { e["routing-keys"] = []any{"stock.rejected.v1"}; return []any{e} }, false, false},
		{"missing route", func(e amqp.Table) any { delete(e, "routing-keys"); return []any{e} }, false, true},
		{"wrong key type", func(e amqp.Table) any { e["routing-keys"] = []any{true}; return []any{e} }, false, true},
		{"wrong width", func(e amqp.Table) any { e["count"] = int32(1); return []any{e} }, false, true},
		{"zero", func(e amqp.Table) any { e["count"] = int64(0); return []any{e} }, false, true},
		{"not a table", func(e amqp.Table) any { return []any{e, "PRIVATE"} }, false, true},
		{"not an array", func(e amqp.Table) any { return e }, false, true},
		{"ambiguous pair", func(e amqp.Table) any { return []any{e, e} }, false, true},
		{"empty", func(amqp.Table) any { return []any{} }, false, true},
		{"over limit", func(amqp.Table) any { return make([]any, 257) }, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := changed()
			d.exchange, d.routingKey = "warehouse.dead", "stock.rejected.v1"
			entry := amqp.Table{"queue": "stock.reserve", "reason": "rejected", "exchange": "warehouse.commands", "routing-keys": []any{"stock.reserve.v1"}, "count": int64(9007199254740993)}
			if history := tc.edit(entry); history != nil {
				d.headers["x-death"] = history
			}
			o := newObservation(transportConfig())
			if err := o.add(d); err != nil {
				t.Fatal(err)
			}
			entry["count"] = int64(666) // mutate the driver's copy after delivery
			actual, err := envelope(o.history[0])
			if tc.malformed {
				if !errors.Is(err, errDeath) || strings.Contains(err.Error(), "PRIVATE") {
					t.Fatal("expected a safe metadata error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var s stepport.Scenario
			err = s.Match(want, actual, stepport.MatchOptions{AllowExtraFields: true})
			if (err == nil) != tc.match {
				t.Fatalf("unexpected death match: %v", err)
			}
			if tc.match {
				actual["routingKey"] = "stock.reserve.v1"
				if s.Match(want, actual, stepport.MatchOptions{AllowExtraFields: true}) == nil {
					t.Fatal("original key replaced current key")
				}
				raw, err := json.Marshal(actual)
				if err != nil || !strings.Contains(string(raw), "9007199254740993") {
					t.Fatal("lost int64 count")
				}
			}
		})
	}
}
