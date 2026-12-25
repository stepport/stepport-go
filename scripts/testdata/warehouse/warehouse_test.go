// The warehouse is a disposable HTTP application with an AMQP adapter.
// It deliberately has no framework imports. Each trial owns a fresh instance.
package warehouse_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	eventKey   = "stock.changed.v1"
	commandKey = "stock.reserve.v1"
	quantity   = 2
)

type fault string

const (
	wrongCorrelation fault = "wrongCorrelation"
	lateDuplicate    fault = "lateDuplicate"
	unroutable       fault = "unroutable"
	noEffect         fault = "noEffect"
)

func (f fault) route() string {
	if f == unroutable {
		return "stock.unbound.v1"
	}
	return commandKey
}

// A socket guard also covers stalled handshakes and synchronous channel RPCs.
func connect(t *testing.T, raw string) (*amqp.Connection, error) {
	t.Helper()
	var guard *time.Timer
	conn, err := amqp.DialConfig(raw, amqp.Config{
		Dial: func(network, addr string) (net.Conn, error) {
			socket, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(t.Context(), network, addr)
			if err == nil {
				guard = time.AfterFunc(10*time.Second, func() { _ = socket.Close() })
			}
			return socket, err
		},
	})
	if err != nil {
		if guard != nil {
			guard.Stop()
		}
		return nil, err
	}
	t.Cleanup(func() {
		guard.Reset(2 * time.Second)
		err := conn.CloseDeadline(time.Now().Add(2 * time.Second))
		if stopped := guard.Stop(); err != nil || !stopped {
			t.Error("warehouse connection cleanup failed")
		}
	})
	return conn, nil
}

func channel(t *testing.T, role string) *amqp.Channel {
	t.Helper()
	conn, err := connect(t, os.Getenv("RABBITMQ_"+role+"_URL"))
	if err != nil {
		t.Fatal("warehouse connection failed")
	}
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal("warehouse channel failed")
	}
	return ch
}

func denyOtherScope(t *testing.T) {
	local := os.Getenv("RABBITMQ_COMMAND_URL")
	foreign := os.Getenv("RABBITMQ_OTHER_VHOST")
	u, err := url.Parse(local)
	if err != nil || foreign == "" || strings.Contains(foreign, "/") || u.Path == "/"+foreign {
		t.Fatal("need two virtual hosts")
	}
	if _, err := connect(t, local); err != nil {
		t.Fatal("local command account unavailable")
	}
	u.Path = "/" + foreign
	_, err = connect(t, u.String())
	var rejection *amqp.Error
	if !errors.As(err, &rejection) || (rejection.Code != amqp.AccessRefused && rejection.Code != amqp.NotAllowed) {
		t.Fatal("expected an explicit cross-scope denial")
	}
}

// The direct client and the application each own a single publishing channel.
// A confirm may follow a mandatory return even when nothing was routed.
type publisher struct {
	channel  *amqp.Channel
	returns  <-chan amqp.Return
	confirms <-chan amqp.Confirmation
	tag      uint64
}

func newPublisher(t *testing.T, role string) *publisher {
	t.Helper()
	ch := channel(t, role)
	if ch.Confirm(false) != nil {
		t.Fatal("cannot enable publisher confirms")
	}
	return &publisher{channel: ch, returns: ch.NotifyReturn(make(chan amqp.Return, 1)), confirms: ch.NotifyPublish(make(chan amqp.Confirmation, 1))}
}

var errNoRoute = errors.New("unroutable command")

func (p *publisher) send(parent context.Context, exchange, key string, msg amqp.Publishing) error {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	p.tag++
	if p.channel.PublishWithContext(ctx, exchange, key, true, false, msg) != nil {
		return errors.New("publish failed")
	}
	select {
	case ack, ok := <-p.confirms:
		if !ok || !ack.Ack || ack.DeliveryTag != p.tag {
			return errors.New("confirmation unavailable")
		}
		select {
		case returned, ok := <-p.returns:
			if !ok || returned.MessageId != msg.MessageId || returned.ReplyCode != amqp.NoRoute {
				return errors.New("unexpected return")
			}
			return errNoRoute
		default:
			return nil
		}
	case <-ctx.Done():
		return errors.New("confirmation timeout")
	}
}

type warehouse struct {
	url       string
	fault     fault
	events    *publisher
	mu        sync.Mutex
	batch     string
	message   amqp.Publishing
	processed chan struct{}
	result    reservation
	attempts  atomic.Int32
}

type reservation struct {
	ID        string `json:"id"`
	SKU       string `json:"sku"`
	Reserved  int    `json:"reserved"`
	Available int    `json:"available"`
}

func start(t *testing.T, f fault) *warehouse {
	t.Helper()
	w := &warehouse{fault: f, events: newPublisher(t, "APP"), processed: make(chan struct{})}
	ch := channel(t, "APP")
	if ch.Qos(1, 0, false) != nil {
		t.Fatal("warehouse prefetch failed")
	}
	commands, err := ch.Consume("stock.reservations", "", false, true, false, false, nil)
	if err != nil {
		t.Fatal("warehouse worker unavailable")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-t.Context().Done():
			return
		case d, ok := <-commands:
			if !ok {
				return
			}
			w.attempts.Add(1)
			order := w.reserve(d)
			if order.ID == "" || d.Ack(false) != nil {
				t.Error("invalid reservation or acknowledgement")
				return
			}
			w.result = order
			close(w.processed)
		}
	}()
	t.Cleanup(func() {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("warehouse worker did not stop")
		}
	})
	mux := http.NewServeMux()
	mux.HandleFunc("POST /arrivals/{batch}", w.arrive)
	mux.HandleFunc("GET /reservations/{id}", w.lookup)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	w.url = server.URL
	t.Setenv("WAREHOUSE_URL", w.url)
	return w
}

func (w *warehouse) arrive(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.batch = r.PathValue("batch")
	if uuid.Validate(w.batch) != nil || w.message.MessageId != "" {
		rw.WriteHeader(409)
		return
	}
	w.message = amqp.Publishing{
		MessageId: uuid.NewString(), CorrelationId: w.batch, Type: eventKey, ContentType: "application/json",
		Headers: amqp.Table{"zone": "north", "correlationId": "PRIVATE-ORIGIN", "revision": int64(9007199254740993)},
		Body:    []byte(`{"sku":"PRIVATE-SKU","available":10}`),
	}
	if w.fault == wrongCorrelation {
		w.message.CorrelationId = "PRIVATE-BATCH"
	}
	if w.events.send(r.Context(), "warehouse.events", eventKey, w.message) != nil {
		rw.WriteHeader(502)
		return
	}
	rw.WriteHeader(201)
}

// Inject the extra copy only after the first successful receipt check.
func (w *warehouse) replay(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(250 * time.Millisecond):
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.events.send(ctx, "warehouse.events", eventKey, w.message)
}

func (w *warehouse) reserve(d amqp.Delivery) reservation {
	w.mu.Lock()
	defer w.mu.Unlock()
	var order map[string]any
	if d.Exchange != "warehouse.commands" || d.RoutingKey != commandKey || d.Type != commandKey ||
		d.ContentType != "application/json" || d.CorrelationId != w.batch || uuid.Validate(d.MessageId) != nil ||
		d.MessageId == w.message.MessageId || d.Headers["zone"] != "north" || d.Headers["priority"] != true ||
		json.Unmarshal(d.Body, &order) != nil || len(order) != 2 || order["sku"] != "PRIVATE-SKU" || order["quantity"] != float64(quantity) {
		return reservation{}
	}
	reserved := quantity
	if w.fault == noEffect {
		reserved = 0
	}
	return reservation{ID: d.MessageId, SKU: order["sku"].(string), Reserved: reserved, Available: 10 - reserved}
}

// Each read waits for the worker independently of publisher confirmation.
// An ineffective consumer acknowledges the command but reserves no units.
func (w *warehouse) lookup(rw http.ResponseWriter, r *http.Request) {
	select {
	case <-r.Context().Done():
	case <-time.After(2 * time.Second):
		rw.WriteHeader(504)
	case <-w.processed:
		order := w.result
		switch {
		case order.ID != r.PathValue("id"):
			rw.WriteHeader(409)
		case order.Reserved == 0:
			rw.WriteHeader(404)
		default:
			rw.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(rw).Encode(order)
		}
	}
}

func (w *warehouse) checkAttempts(t *testing.T, want int32) {
	t.Helper()
	if got := w.attempts.Load(); got != want {
		t.Fatalf("expected %d worker attempts, got %d", want, got)
	}
}
