//go:build acceptance

package rabbitmq

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"
)

func brokerChannel(t *testing.T, name string) *amqp.Channel {
	t.Helper()
	raw := os.Getenv(name)
	if raw == "" {
		t.Fatalf("missing %s", name)
	}
	conn, err := amqp.Dial(raw)
	if err != nil {
		t.Fatalf("cannot open %s", name)
	}
	t.Cleanup(func() {
		if err := conn.CloseDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Errorf("cannot close %s", name)
		}
	})
	ch, err := conn.Channel()
	if err != nil {
		t.Fatalf("cannot open channel for %s", name)
	}
	return ch
}

// Run on a fresh, scoped profile before sending any HTTP requests. The
// reference subscriber already has its own queue and binding. Only this
// synthetic delivery is acknowledged there, using its own credentials.
func TestIndependentBroker(t *testing.T) {
	c := transportConfig()
	c.URL = os.Getenv("RABBITMQ_OBSERVER_URL")
	if err := validateConfig(c); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	// A failed bind happens after the exclusive queue has been acquired.
	// This triggers the same partial-setup cleanup as a cancelled consumer.
	if failed, err := start(ctx, c, Binding{Exchange: "missing.events", Key: "#"}); failed != nil || err == nil ||
		!strings.Contains(err.Error(), "binding failed") || strings.Contains(err.Error(), "cleanup") {
		t.Fatalf("expected an isolated binding failure, got %v", err)
	}

	reference := brokerChannel(t, "RABBITMQ_REFERENCE_URL")
	copies, err := reference.Consume("payment.reference", "", false, false, false, false, nil)
	if err != nil {
		t.Fatal("cannot start reference subscriber")
	}
	publisher := brokerChannel(t, "RABBITMQ_APP_URL")
	const key = "payment.authorized.v1"
	b := Binding{Exchange: "payment.events", Key: "payment.authorized.v2", AdditionalKeys: []string{key}}
	o, err := start(ctx, c, b)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := o.close(context.Background()); err != nil {
			t.Error(err)
		}
	})

	// Publish immediately via the extra binding. A ready observer must
	// have installed every key and its consumer before returning.
	id := uuid.NewString()
	body := []byte(`{"probe":true}`)
	if err := publisher.PublishWithContext(ctx, b.Exchange, key, true, false, amqp.Publishing{
		MessageId: id, ContentType: "application/json", Headers: amqp.Table{"schemaVersion": int32(1)}, Body: body,
	}); err != nil {
		t.Fatal("independent publish failed")
	}
	select {
	case copy, ok := <-copies:
		if !ok || copy.MessageId != id || copy.RoutingKey != key || !bytes.Equal(copy.Body, body) {
			t.Fatal("reference subscriber missed its independent copy")
		}
		if err := copy.Ack(false); err != nil {
			t.Fatal("reference acknowledgement failed")
		}
	case <-ctx.Done():
		t.Fatal("reference delivery timed out")
	}

	for {
		entries, notify, err := o.snapshot()
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) > 0 {
			d := entries[0]
			if d.messageID != id || d.exchange != b.Exchange || d.routingKey != key || d.headers["schemaVersion"] != int32(1) ||
				d.at.Before(o.ready) || !bytes.Equal(d.body, body) {
				t.Fatal("incorrect observation")
			}
			break
		}
		select {
		case <-notify:
		case <-ctx.Done():
			t.Fatal("observer delivery timed out")
		}
	}

	// Closing the underlying connection separately must invalidate past
	// evidence. A subsequent scenario cleanup can still safely run twice.
	if err := o.connection.CloseDeadline(time.Now().Add(c.CleanupTimeout)); err != nil {
		t.Fatal("cannot interrupt observer")
	}
	select {
	case <-o.done:
	case <-ctx.Done():
		t.Fatal("interrupted worker did not exit")
	}
	if history, _, err := o.snapshot(); err == nil || len(history) != 0 {
		t.Fatal("disconnect left usable evidence")
	}
	// The only delivery used an additional key. A broken observer
	// cannot establish absence on the primary route.
	if err := countDeliveries(ctx, o, b, time.Second, 0); err == nil || !strings.Contains(err.Error(), "incomplete observation") {
		t.Fatal("lost connection did not invalidate the count")
	}
	if err := o.close(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// An observer that disappears after registration cannot prove that no
// command was dead-lettered. This control never reads the application DLQ.
func TestDeadLetterLoss(t *testing.T) {
	c := transportConfig()
	c.URL = os.Getenv("RABBITMQ_OBSERVER_URL")
	b := Binding{Name: "dead", Exchange: "payment.dead", Key: "payment.refund.rejected.v1"}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	o, err := start(ctx, c, b)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := o.close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	}()
	if err := o.connection.CloseDeadline(time.Now().Add(c.CleanupTimeout)); err != nil {
		t.Fatal("could not close dead-letter observer")
	}
	select {
	case <-o.done:
	case <-ctx.Done():
		t.Fatal("observer did not stop")
	}
	if err := countDeliveries(ctx, o, b, time.Second, 0); err == nil || !strings.Contains(err.Error(), "incomplete observation") {
		t.Fatal("lost dead-letter observation did not invalidate absence")
	}
}
