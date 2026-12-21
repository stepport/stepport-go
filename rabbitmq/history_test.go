package rabbitmq

import (
	"errors"
	"strings"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

func TestRetainedHistory(t *testing.T) {
	o := newObservation(transportConfig())
	body := []byte("body")
	data := []byte("value")
	nested := amqp.Table{"list": []any{data, int16(10), nil, true, amqp.Decimal{}, time.Now(), float32(1)}}
	headers := map[string]any{"schema": int32(1), "nested": nested}
	_, first, _ := o.snapshot()
	if err := o.add(delivery{at: o.ready, headers: headers, body: body}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-first:
	default:
		t.Fatal("missing arrival notification")
	}
	prior, changed, err := o.snapshot()
	if err != nil || len(prior) != 1 || cap(prior) != 1 {
		t.Fatalf("unexpected initial history, error %v", err)
	}

	// Reuse the source buffers. Neither nested changes nor later deliveries
	// may rewrite the earlier event or alter the type of a header.
	body[0] = 'x'
	data[0] = 'x'
	headers["schema"] = int64(1)
	delete(nested, "list")
	if err := o.add(delivery{at: time.Now(), headers: headers, body: body}); err != nil {
		t.Fatal(err)
	}
	entries, next, err := o.snapshot()
	if err != nil || len(entries) != 2 || len(prior) != 1 || changed == next {
		t.Fatalf("unexpected second history, error %v", err)
	}
	a, b := entries[0], entries[1]
	items := a.headers["nested"].(map[string]any)["list"].([]any)
	if string(a.body) != "body" || a.headers["schema"] != int32(1) || string(items[0].([]byte)) != "value" ||
		string(b.body) != "xody" || b.headers["schema"] != int64(1) {
		t.Fatal("history changed or lost AMQP types")
	}
}

func TestHistoryLimits(t *testing.T) {
	// Six short-string lengths, four bytes for the table length and
	// a one-byte body. Exact-capacity snapshots are accepted.
	const cost = 11
	var deep any
	for range 17 {
		deep = []any{deep}
	}
	for _, tc := range []struct {
		name               string
		count, body, total int
		overflow           delivery
		want               string
	}{
		{"count", 1, 1, 128, delivery{correlationID: "unrelated"}, "delivery limit"},
		{"per body", 2, 1, 128, delivery{body: []byte("sensitive")}, "body byte limit"},
		{"total", 2, 1, cost, delivery{}, "total byte limit"},
		{"properties", 2, 1, 2 * cost, delivery{messageID: "sensitive"}, "total byte limit"},
		{"table", 2, 1, 2*cost + 8, delivery{headers: map[string]any{"k": "sensitive"}}, "total byte limit"},
		{"oversized array", 2, 1, 2*cost + 8, delivery{headers: map[string]any{"k": []any{1, 2, 3, 4}}}, "total byte limit"},
		{"depth", 2, 1, 2048, delivery{headers: map[string]any{"k": deep}}, "nesting limit"},
		{"type", 2, 1, 2048, delivery{headers: map[string]any{"k": struct{}{}}}, "unsupported header"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := transportConfig()
			c.MaxDeliveries, c.MaxBodyBytes, c.MaxTotalBytes = tc.count, tc.body, tc.total
			o := newObservation(c)
			if err := o.add(delivery{body: []byte("1")}); err != nil {
				t.Fatal(err)
			}
			_, notify, _ := o.snapshot()
			err := o.add(tc.overflow)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "sensitive") {
				t.Fatalf("bad overflow error %v", err)
			}
			select {
			case <-notify:
			default:
				t.Fatal("no failure notification")
			}
			o.fail(errors.New("another failure"))
			history, _, cause := o.snapshot()
			if !errors.Is(cause, err) || len(history) != 0 || !errors.Is(o.add(delivery{}), err) {
				t.Fatal("terminal failure did not invalidate the history")
			}
		})
	}
}
