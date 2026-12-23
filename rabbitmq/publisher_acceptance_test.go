//go:build acceptance

package rabbitmq

import (
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"
)

// Interrupt broker replies only after setup. The independent consumer
// still has to receive the real publication in both failure modes.
type replyGate struct {
	client net.Conn
	hold   atomic.Bool
	wait   <-chan struct{}
}

func (g *replyGate) Write(b []byte) (int, error) {
	if g.hold.Load() {
		if g.wait != nil {
			<-g.wait
		}
		return 0, io.ErrClosedPipe
	}
	return g.client.Write(b)
}

func interruptReplies(t *testing.T, ctx context.Context, wait bool) Publisher {
	t.Helper()
	u, err := url.Parse(os.Getenv("RABBITMQ_COMMAND_URL"))
	if err != nil || u.Host == "" {
		t.Fatal("missing RabbitMQ command address")
	}
	server, err := new(net.Dialer).DialContext(ctx, "tcp", u.Host)
	if err != nil {
		t.Fatal("cannot connect to RabbitMQ")
	}
	t.Cleanup(func() { _ = server.Close() })
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	u.Host = listener.Addr().String()
	gate := new(replyGate)
	if wait {
		gate.wait = ctx.Done()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		client, err := listener.Accept()
		if err != nil {
			return
		}
		gate.client = client
		_ = client.SetDeadline(time.Now().Add(10 * time.Second))
		_ = server.SetDeadline(time.Now().Add(10 * time.Second))
		sent := make(chan struct{})
		go func() {
			defer close(sent)
			_, _ = io.Copy(server, client)
			_ = server.Close()
		}()
		_, _ = io.Copy(gate, server)
		_ = client.Close()
		<-sent
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		_ = server.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("RabbitMQ reply proxy did not stop")
		}
	})
	p := NewPublisher(PublisherConfig{URL: u.String(), CleanupTimeout: time.Second})
	p.open = func(ctx context.Context, raw string) (*publication, error) {
		attempt, err := openPublication(ctx, raw)
		gate.hold.Store(true)
		return attempt, err
	}
	return p
}

func TestPublishOutcome(t *testing.T) {
	reference := brokerChannel(t, "RABBITMQ_REFERENCE_URL")
	copies, err := reference.Consume("payment.command.reference", "", false, false, false, false, nil)
	if err != nil {
		t.Fatal("cannot register the command reference consumer")
	}
	for _, name := range []string{"timeout", "loss"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			p := interruptReplies(t, ctx, name == "timeout")
			d := Destination{Name: "inventory", Exchange: "payment.commands", Key: "stock.reserve.v1"}
			msg := amqp.Publishing{MessageId: uuid.NewString(), CorrelationId: uuid.NewString(), Type: d.Key,
				ContentType: "application/json", Headers: amqp.Table{"schemaVersion": int32(1)}, Body: []byte(`{"sku":"book-1"}`)}
			err := p.send(ctx, d, msg)
			if !errors.Is(err, errUnknown) || errors.Is(err, context.DeadlineExceeded) != (name == "timeout") ||
				strings.Contains(err.Error(), "amqp://") || strings.Contains(err.Error(), msg.MessageId) {
				t.Fatal("expected a sanitized, unknown publish outcome")
			}
			select {
			case copy, ok := <-copies:
				if !ok || copy.MessageId != msg.MessageId || copy.RoutingKey != d.Key || copy.Exchange != d.Exchange ||
					copy.Ack(false) != nil {
					t.Fatal("missing or unexpected reference command")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("independent command observation timed out")
			}
		})
	}
}
