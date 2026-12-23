package warehouse_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"
)

// Baseline with the same application, roles, expectations and fault controls.
// No StepPort steps, templates or Godog hooks participate in this path.
func (w *warehouse) runDirect(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	ch := channel(t, "OBSERVER")
	if ch.Qos(1, 0, false) != nil {
		t.Fatal("observer prefetch failed")
	}
	q, err := ch.QueueDeclare("", false, true, true, false, nil)
	if err != nil || ch.QueueBind(q.Name, eventKey, "warehouse.events", false, nil) != nil {
		t.Fatal("observer setup failed")
	}
	copies, err := ch.Consume(q.Name, "", false, true, false, false, nil)
	if err != nil {
		t.Fatal("observer unavailable")
	}
	end := time.Now().Add(2 * time.Second)
	batch := uuid.NewString()
	if status, _ := getResponse(t, ctx, http.MethodPost, w.url+"/arrivals/"+batch); status != 201 {
		t.Fatal("restock failed")
	}

	select {
	case <-ctx.Done():
		t.Fatal("missing arrival")
	case <-time.After(time.Until(end)):
		t.Fatal("late arrival")
	case d, ok := <-copies:
		var item struct {
			SKU       string
			Available int
		}
		if !ok || !time.Now().Before(end) || d.Exchange != "warehouse.events" || d.RoutingKey != eventKey ||
			d.Type != eventKey || d.ContentType != "application/json" || uuid.Validate(d.MessageId) != nil ||
			len(d.Headers) != 3 || d.Headers["zone"] != "north" || d.Headers["revision"] != int64(9007199254740993) ||
			d.Headers["correlationId"] != "PRIVATE-ORIGIN" || json.Unmarshal(d.Body, &item) != nil ||
			item.SKU != "PRIVATE-SKU" || item.Available != 10 || d.Ack(false) != nil {
			t.Fatal("arrival envelope mismatch")
		}
		if (d.CorrelationId != batch) != (w.fault == wrongCorrelation) {
			t.Fatal("unexpected correlation result")
		}
		if w.fault == wrongCorrelation {
			return
		}
		if w.fault == lateDuplicate && w.replay(ctx) != nil {
			t.Fatal("duplicate injection failed")
		}
		select {
		case <-ctx.Done():
			t.Fatal("incomplete observation")
		case duplicate, ok := <-copies:
			if !ok || w.fault != lateDuplicate || !time.Now().Before(end) || duplicate.MessageId != d.MessageId || duplicate.Ack(false) != nil {
				t.Fatal("unexpected duplicate or observer loss")
			}
			return
		case <-time.After(time.Until(end)):
			if w.fault == lateDuplicate || ch.IsClosed() {
				t.Fatal("missed duplicate or observer loss")
			}
		}
		w.sendDirect(t, ctx, batch, item.SKU)
	}
}

func (w *warehouse) sendDirect(t *testing.T, ctx context.Context, batch, sku string) {
	t.Helper()
	id := uuid.NewString()
	body, err := json.Marshal(map[string]any{"sku": sku, "quantity": 2})
	if err != nil {
		t.Fatal("reservation encoding failed")
	}
	msg := amqp.Publishing{MessageId: id, CorrelationId: batch, Type: commandKey, ContentType: "application/json",
		Headers: amqp.Table{"zone": "north", "priority": true}, Body: body}
	err = newPublisher(t, "COMMAND").send(ctx, "warehouse.commands", w.fault.route(), msg)
	if w.fault == unroutable {
		if !errors.Is(err, errNoRoute) {
			t.Fatal("expected mandatory return")
		}
		return
	}
	if err != nil {
		t.Fatal("reservation confirmation failed")
	}
	status, raw := getResponse(t, ctx, http.MethodGet, w.url+"/reservations/"+id)
	if w.fault == noEffect {
		if status != 404 {
			t.Fatal("expected a confirmed command with no effect")
		}
		return
	}
	var order reservation
	if status != 200 || json.Unmarshal(raw, &order) != nil || order != (reservation{ID: id, SKU: sku, Reserved: 2, Available: 8}) {
		t.Fatal("reservation effect mismatch")
	}
}

func getResponse(t *testing.T, ctx context.Context, method, address string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		t.Fatal("invalid warehouse request")
	}
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal("warehouse request failed")
	}
	defer func() { _ = response.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 4097))
	if err != nil || len(raw) > 4096 {
		t.Fatal("invalid warehouse response")
	}
	return response.StatusCode, raw
}
