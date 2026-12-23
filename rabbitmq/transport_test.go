package rabbitmq

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

func transportConfig() Config {
	return Config{
		URL:          "amqp://reader:synthetic@127.0.0.1/run-test",
		SetupTimeout: 5 * time.Second, CleanupTimeout: 2 * time.Second,
		MaxDeliveries: 32, MaxBodyBytes: 64 << 10, MaxTotalBytes: 1 << 20,
	}
}

func TestTransportValidation(t *testing.T) {
	c := transportConfig()
	if err := validateConfig(c); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		"amqp://127.0.0.1/run", "amqp://reader@localhost", "amqp://x:synthetic@localhost:65536",
		"https://x:synthetic@localhost", "amqp://:synthetic@localhost", "amqp://x:synthetic@:5672",
		"amqp://x:synthetic@localhost:0", c.URL + "?heartbeat=0", c.URL + "#fragment",
		c.URL + "%00", c.URL + "%xy", c.URL + strings.Repeat("a", 255),
	} {
		copy := c
		copy.URL = invalid
		if err := validateConfig(copy); err == nil || strings.Contains(err.Error(), "synthetic") {
			t.Fatalf("invalid URL accepted or leaked, error %v", err)
		}
	}
	for _, edit := range []func(*Config){
		func(c *Config) { c.SetupTimeout = 0 }, func(c *Config) { c.CleanupTimeout = time.Hour },
		func(c *Config) { c.MaxDeliveries = 4097 }, func(c *Config) { c.MaxBodyBytes = 0 },
		func(c *Config) { c.MaxTotalBytes = 64<<20 + 1 }, func(c *Config) { c.MaxTotalBytes = c.MaxBodyBytes - 1 },
	} {
		copy := c
		edit(&copy)
		if validateConfig(copy) == nil {
			t.Fatal("invalid budget accepted")
		}
	}
	for _, valid := range []Binding{
		{Exchange: "warehouse.events", Key: "stock.*"},
		{Exchange: "warehouse.events", Key: "#"},
		{Exchange: "warehouse.events", Key: "stock.v1", AdditionalKeys: []string{"shipments.#", "another-route"}},
	} {
		if err := validateBinding(valid); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []Binding{
		{Key: "*"}, {Exchange: "warehouse.events"}, {Exchange: "payment.commands", Key: "#"},
		{Exchange: "Payment.Commands.v1", Key: "refund"}, {Exchange: "*.events", Key: "#"},
		{Exchange: "x", Key: "not a route"}, {Exchange: "x", Key: "x..y"},
		{Exchange: "x", Key: "stock.*", AdditionalKeys: []string{"other"}},
		{Exchange: "x", Key: "stock.#", AdditionalKeys: []string{"other"}},
		{Exchange: "x", Key: strings.Repeat("x", 256)}, {Exchange: "x", Key: "a", AdditionalKeys: []string{"a"}},
		{Exchange: "x", Key: "a", AdditionalKeys: []string{"b", "b"}}, {Exchange: "x", Key: "a", AdditionalKeys: make([]string, 16)},
	} {
		if validateBinding(bad) == nil {
			t.Fatal("invalid event binding accepted")
		}
	}
}

func TestSetupCancellation(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	if err := ln.(*net.TCPListener).SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	c := transportConfig()
	c.URL = "amqp://reader:synthetic@" + ln.Addr().String() + "/run"
	b := Binding{Exchange: "warehouse.events", Key: "#"}
	cancelled, stop := context.WithCancel(t.Context())
	stop()
	if o, err := start(cancelled, c, b); o != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("pre-cancelled setup was attempted")
	}

	// A stalled AMQP handshake must not keep the socket alive after the
	// caller cancels. Wait for the protocol header before cancelling.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := start(ctx, c, b)
		result <- err
	}()
	peer, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = peer.Close() }()
	if err := peer.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var header [8]byte
	if _, err := io.ReadFull(peer, header[:]); err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := peer.Read(header[:]); !errors.Is(err, io.EOF) {
		t.Fatalf("socket not closed, got %v", err)
	}
	if err := <-result; !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "synthetic") {
		t.Fatalf("expected safe cancellation, got %v", err)
	}
}

type testAck struct {
	amqp.Acknowledger
	tag      uint64
	multiple bool
	err      error
}

func (a *testAck) Ack(tag uint64, multiple bool) error {
	a.tag, a.multiple = tag, multiple
	return a.err
}

func TestCollectorLoss(t *testing.T) {
	for _, tc := range []string{"channel", "consumer", "delivery stream", "acknowledgement", "body byte limit"} {
		t.Run(tc, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				o := newObservation(transportConfig())
				o.stop, o.done = make(chan struct{}), make(chan struct{})
				messages := make(chan amqp.Delivery, 1)
				closed := make(chan *amqp.Error, 1)
				cancelled := make(chan string, 1)
				ack := &testAck{}
				messages <- amqp.Delivery{
					Acknowledger: ack, DeliveryTag: 3, Body: []byte("sensitive"), MessageId: "first",
					RoutingKey: "a", CorrelationId: "b", ContentType: "application/json", Type: "v1",
				}
				go o.collect(subscription{messages, cancelled, closed})
				synctest.Wait()
				events, _, err := o.snapshot()
				if err != nil || len(events) != 1 || events[0].at.Before(o.ready) || events[0].messageID != "first" || ack.tag != 3 || ack.multiple {
					t.Fatal("missed immediate delivery or invalid acknowledgement")
				}
				switch tc {
				case "channel":
					closed <- &amqp.Error{Reason: "sensitive"}
				case "consumer":
					cancelled <- "sensitive"
				case "delivery stream":
					close(messages)
				case "acknowledgement":
					ack.err = errors.New("sensitive")
					messages <- amqp.Delivery{Acknowledger: ack, DeliveryTag: 4}
				case "body byte limit":
					messages <- amqp.Delivery{Acknowledger: ack, DeliveryTag: 5, Body: make([]byte, o.maxBody+1)}
				}
				<-o.done
				events, _, err = o.snapshot()
				if err == nil || len(events) != 0 || !strings.Contains(err.Error(), tc) || strings.Contains(err.Error(), "sensitive") || ack.tag == 5 {
					t.Fatalf("loss did not invalidate evidence, got %v", err)
				}
				if err := o.close(t.Context()); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}

func TestConcurrentCollectors(t *testing.T) {
	var group sync.WaitGroup
	for id := range 12 {
		group.Go(func() {
			o := newObservation(transportConfig())
			o.stop, o.done = make(chan struct{}), make(chan struct{})
			messages := make(chan amqp.Delivery, 8)
			go o.collect(subscription{deliveries: messages})
			defer func() {
				if err := o.close(t.Context()); err != nil {
					t.Error(err)
				}
				if err := o.close(t.Context()); err != nil {
					t.Error(err)
				}
			}()
			for i := range 8 {
				messages <- amqp.Delivery{Acknowledger: &testAck{}, Body: []byte{byte(id), byte(i)}}
			}
			for {
				events, notify, err := o.snapshot()
				if err != nil {
					t.Error(err)
					return
				}
				for i, d := range events {
					if d.body[0] != byte(id) || d.body[1] != byte(i) {
						t.Error("shared or reordered history")
						return
					}
				}
				if len(events) == 8 {
					return
				}
				<-notify
			}
		})
	}
	group.Wait()
}

func TestBoundedCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := transportConfig()
		o := newObservation(c)
		o.stop, o.done = make(chan struct{}), make(chan struct{})
		before := time.Now()
		err := o.close(t.Context())
		if err == nil || !strings.Contains(err.Error(), "timed out") || time.Since(before) != c.CleanupTimeout {
			t.Fatalf("cleanup did not honor its own deadline, got %v", err)
		}
		close(o.done)
		if !errors.Is(o.close(t.Context()), err) {
			t.Fatal("repeated cleanup lost the failure")
		}
	})
}

func TestBrokerConnectionCloseDeadline(t *testing.T) {
	for _, mode := range []string{"healthy", "stalled"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				deadline := start.Add(time.Second)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				socketClosed := make(chan struct{})
				abort := func() { close(socketClosed) }
				c := brokerConnection{
					abort: abort, detach: context.AfterFunc(ctx, abort),
					closeDriver: func(got time.Time) error {
						if got != deadline {
							t.Fatal("cleanup deadline changed")
						}
						cancel() // cleanup is independent of the original request
						if mode == "stalled" {
							// A driver that keeps renewing its read deadline can only be
							// unblocked by closing the underlying socket.
							select {
							case <-socketClosed:
								return io.ErrClosedPipe
							case <-time.After(2 * time.Second):
								t.Fatal("driver outlived cleanup")
							}
						}
						return nil
					},
				}
				err := c.CloseDeadline(deadline)
				if mode == "stalled" {
					if !errors.Is(err, context.DeadlineExceeded) || !time.Now().Equal(deadline) {
						t.Fatalf("wrong timeout at %s: %v", time.Since(start), err)
					}
				} else {
					time.Sleep(2 * time.Second)
					if err != nil {
						t.Fatal(err)
					}
					select {
					case <-socketClosed:
						t.Fatal("cleanup left its socket timer armed")
					default:
					}
				}
			})
		})
	}
}
