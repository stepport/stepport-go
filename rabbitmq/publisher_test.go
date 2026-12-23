package rabbitmq

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cucumber/godog"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/fixture"
)

type publishContract struct {
	Version     int
	Destination Destination
	Fixture     json.RawMessage
	Variables   map[string]any
	Cases       []struct {
		Name, Outcome string
		Dispatches    int
	}
}

func publishExamples(t *testing.T) publishContract {
	t.Helper()
	f, err := os.Open("../spec/rabbitmq-send.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var c publishContract
	dec := json.NewDecoder(f)
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil || c.Version != 1 || len(c.Cases) != 14 {
		t.Fatalf("invalid portable send contract: %v", err)
	}
	return c
}

func publisherConfig() PublisherConfig {
	return PublisherConfig{URL: "amqp://publisher:PRIVATE@localhost/test", Timeout: 2 * time.Second,
		CleanupTimeout: time.Second, MaxBodyBytes: 64 << 10}
}

func TestPublisherRegistration(t *testing.T) {
	d := publishExamples(t).Destination
	c := publisherConfig()
	invalid := func(ext stepport.Extension) {
		t.Helper()
		s := stepport.New()
		s.Use(ext)
		if err := s.Validate(); err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatalf("expected safe registration error, got %v", err)
		}
	}
	invalid(NewPublisher(c))
	invalid(NewPublisher(c, d, d))
	for _, edit := range []func(*PublisherConfig){
		func(c *PublisherConfig) { c.URL += "?password=PRIVATE" },
		func(c *PublisherConfig) { c.Timeout = 0 },
		func(c *PublisherConfig) { c.Timeout = 2 * time.Minute },
		func(c *PublisherConfig) { c.CleanupTimeout = -1 },
		func(c *PublisherConfig) { c.CleanupTimeout = time.Hour },
		func(c *PublisherConfig) { c.MaxBodyBytes = 1 },
		func(c *PublisherConfig) { c.MaxBodyBytes = 16<<20 + 1 },
	} {
		copy := c
		edit(&copy)
		invalid(NewPublisher(copy, d))
	}
	for _, dest := range []Destination{
		{"PRIVATE!", d.Exchange, d.Key}, {d.Name, "", d.Key}, {d.Name, "warehouse.events", d.Key},
		{d.Name, "warehouse.commands.*", d.Key}, {d.Name, d.Exchange, "#"}, {d.Name, d.Exchange, ""},
	} {
		invalid(NewPublisher(c, dest))
	}
	invalid(NewPublisher(c, d).WithObserver(transportConfig(), Binding{Name: "spy", Exchange: d.Exchange, Key: d.Key}))
	targets := []Destination{d}
	p := NewPublisher(c, targets...)
	targets[0].Key = "#"
	for _, tc := range []struct {
		ext           stepport.Extension
		observe, send bool
	}{{p, false, true}, {p.WithObserver(transportConfig(), stock), true, true}, {New(transportConfig(), stock), true, false}} {
		s := stepport.New()
		s.Use(tc.ext)
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
		for example, enabled := range map[string]bool{
			`I start the RabbitMQ observer "stock"`:                         tc.observe,
			`I send a RabbitMQ command to "inventory" using "reserve.json"`: tc.send,
		} {
			if _, err := s.Match(example); enabled && err != nil || !enabled && !errors.Is(err, stepport.ErrUndefined) {
				t.Fatalf("wrong capability for %s: %v", example, err)
			}
		}
	}
}

func TestCommandFixture(t *testing.T) {
	c := publishExamples(t)
	for name, edit := range map[string]func(map[string]any){
		"destination override": func(m map[string]any) { m["exchange"] = "PRIVATE" },
		"missing headers":      func(m map[string]any) { delete(m, "headers") },
		"missing body":         func(m map[string]any) { delete(m, "body") },
		"scalar body":          func(m map[string]any) { m["body"] = "PRIVATE" },
		"unsupported property": func(m map[string]any) { m["properties"].(map[string]any)["userId"] = "PRIVATE" },
		"content type":         func(m map[string]any) { m["properties"].(map[string]any)["contentType"] = "text/plain" },
		"message id":           func(m map[string]any) { m["properties"].(map[string]any)["messageId"] = true },
		"empty type":           func(m map[string]any) { m["properties"].(map[string]any)["type"] = " " },
		"overlong trace":       func(m map[string]any) { m["properties"].(map[string]any)["correlationId"] = strings.Repeat("é", 128) },
		"invalid header name": func(m map[string]any) {
			m["headers"].(map[string]any)["a.b"] = map[string]any{"type": "void", "value": nil}
		},
		"forged death": func(m map[string]any) {
			m["headers"].(map[string]any)["X-death"] = map[string]any{"type": "void", "value": nil}
		},
		"header limit": func(m map[string]any) {
			m["headers"].(map[string]any)["zone"].(map[string]any)["value"] = strings.Repeat("a", 2048)
		},
		"too many headers": func(m map[string]any) {
			for i := 0; i < 17; i++ {
				m["headers"].(map[string]any)[string(rune('a'+i))] = map[string]any{"type": "void", "value": nil}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			value, err := fixture.Decode(c.Fixture)
			if err != nil {
				t.Fatal(err)
			}
			edit(value.(map[string]any))
			if _, err := commandMessage(value, 65536); err != errCommandFixture {
				t.Fatalf("unsafe invalid fixture error: %v", err)
			}
		})
	}
	for _, bad := range []any{
		1, nil, map[string]any{"type": "void"}, map[string]any{"type": "void", "value": false},
		map[string]any{"type": "bool", "value": false, "extra": 1}, map[string]any{"type": "bool", "value": "true"},
		map[string]any{"type": "longstr", "value": false}, map[string]any{"type": "int8", "value": 128},
		map[string]any{"type": "int16", "value": -32769}, map[string]any{"type": "int32", "value": json.Number("2147483648")},
		map[string]any{"type": "int64", "value": json.Number("9007199254740993.1")},
		map[string]any{"type": "int32", "value": "1"}, map[string]any{"type": "float", "value": 1},
	} {
		if _, ok := commandHeader(bad); ok {
			t.Errorf("accepted invalid typed header")
		}
	}
}

func TestSendAction(t *testing.T) {
	c := publishExamples(t)
	dir := t.TempDir()
	t.Chdir(dir)
	for file, content := range map[string]string{
		"suite.yaml": "fixtures: .\n", "reserve.json": string(c.Fixture), "reserve.yaml": string(c.Fixture),
		"invalid.json": `{"PRIVATE":1,"PRIVATE":2}`, "raw.txt": "PRIVATE",
		"oversized.json": strings.Replace(string(c.Fixture), "${sku}", strings.Repeat("A", 64<<10), 1),
		"missing.json":   strings.Replace(string(c.Fixture), "${sku}", "${absent}", 1),
	} {
		if err := os.WriteFile(file, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const send = `When I send a RabbitMQ command to "inventory" using "reserve.json"`
	const destination = "registered RabbitMQ command destination"
	for _, tc := range []struct {
		step, failure string
		sends         int
	}{
		{send, "", 1},
		{send + "\n" + strings.Replace(send, ".json", ".yaml", 1), "", 2},
		{strings.Replace(send, "inventory", "missing", 1), destination, 0},
		{send + "\n  | unexpected |", destination, 0},
		{strings.Replace(send, "reserve.json", "raw.txt", 1), errCommandFixture.Error(), 0},
		{strings.Replace(send, "reserve.json", "invalid.json", 1), errCommandFixture.Error(), 0},
		{strings.Replace(send, "reserve.json", "missing.json", 1), errCommandFixture.Error(), 0},
		{strings.Replace(send, "reserve.json", "oversized.json", 1), errCommandFixture.Error(), 0},
		{strings.Replace(send, "reserve.json", "../reserve.json", 1), errCommandFixture.Error(), 0},
		{strings.Replace(send, "reserve.json", "missing-file.json", 1), errCommandFixture.Error(), 0},
	} {
		p := NewPublisher(publisherConfig(), c.Destination)
		var opened, sent, closed int
		p.open = func(ctx context.Context, raw string) (*publication, error) {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) > p.cfg.Timeout || raw != p.cfg.URL {
				t.Error("publisher ignored configuration")
			}
			opened++
			confirms := make(chan amqp.Confirmation, 1)
			return &publication{
				publish: func(_ context.Context, exchange, key string, mandatory, immediate bool, msg amqp.Publishing) error {
					sent++
					expected := amqp.Publishing{
						MessageId: "reserve-7", CorrelationId: "batch-42", Type: "stock.reserve.v1", ContentType: "application/json",
						Headers: amqp.Table{"schemaVersion": int32(1), "priority": int8(-1), "aisle": int16(318),
							"revision": int64(9007199254740993), "zone": "north", "urgent": false, "note": nil},
						Body: []byte(`{"quantity":2,"revision":9007199254740993,"sku":"book-1"}`),
					}
					if exchange != "warehouse.commands" || key != "stock.reserve.v1" || !mandatory || immediate ||
						!reflect.DeepEqual(msg, expected) {
						t.Error("incorrect route, flags, types or rendered command")
					}
					confirms <- amqp.Confirmation{DeliveryTag: 1, Ack: true}
					return nil
				}, confirms: confirms, close: func(time.Time) error { closed++; return nil },
			}, nil
		}
		s := stepport.New(stepport.WithConfig("suite.yaml"))
		s.Use(p)
		var failed error
		suite := godog.TestSuite{Name: "stock", Options: &godog.Options{
			Strict: true, Output: io.Discard, Format: "progress", Concurrency: 1,
			FeatureContents: []godog.Feature{{Name: "stock.feature", Contents: []byte("Feature: Stock\n Scenario: Reserve\n" + tc.step)}},
		}, ScenarioInitializer: func(sc *godog.ScenarioContext) {
			s.Register(sc)
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				state, _ := stepport.FromContext(ctx)
				for k, v := range c.Variables {
					if err := state.Set(k, v); err != nil {
						return ctx, err
					}
				}
				return ctx, nil
			})
			sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
				failed = err
				return ctx, nil
			})
		}}
		status := suite.Run()
		if status == 0 && tc.failure != "" || status != 0 && (tc.failure == "" || failed == nil || !strings.Contains(failed.Error(), tc.failure) ||
			strings.Contains(failed.Error(), "PRIVATE")) || opened != tc.sends || sent != tc.sends || closed != tc.sends {
			t.Fatalf("unexpected send result %q: %v, opened %d, sent %d, closed %d", tc.step, failed, opened, sent, closed)
		}
	}
}

func TestPublicationOutcomes(t *testing.T) {
	c := publishExamples(t)
	for _, tc := range c.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := NewPublisher(publisherConfig(), c.Destination)
				start := time.Now()
				ctx, cancel := context.WithTimeout(t.Context(), p.cfg.Timeout)
				defer cancel()
				if tc.Name == "canceled before setup" {
					cancel()
				}
				var sent, closed int
				p.open = func(ctx context.Context, _ string) (*publication, error) {
					if tc.Name == "canceled before setup" {
						t.Fatal("opened canceled connection")
					}
					acks := make(chan amqp.Confirmation, 1)
					returned := make(chan amqp.Return, 1)
					lost := make(chan *amqp.Error, 1)
					a := &publication{
						confirms: acks, returns: returned, closed: lost,
						close: func(deadline time.Time) error {
							closed++
							if time.Until(deadline) != p.cfg.CleanupTimeout {
								t.Error("cleanup needs its own deadline")
							}
							return nil
						},
						publish: func(context.Context, string, string, bool, bool, amqp.Publishing) error {
							sent++
							switch tc.Name {
							case "ack":
								acks <- amqp.Confirmation{DeliveryTag: 1, Ack: true}
							case "nack":
								acks <- amqp.Confirmation{DeliveryTag: 1, Ack: false}
							case "unexpected tag":
								acks <- amqp.Confirmation{DeliveryTag: 2, Ack: true}
							case "return then ack":
								returned <- amqp.Return{Body: []byte("PRIVATE")}
								acks <- amqp.Confirmation{DeliveryTag: 1, Ack: true}
							case "return then loss":
								returned <- amqp.Return{Body: []byte("PRIVATE")}
								close(acks)
							case "permission denied":
								lost <- &amqp.Error{Code: amqp.AccessRefused, Reason: "PRIVATE"}
								close(acks)
							case "connection loss":
								close(acks)
							case "write failure":
								return errors.New("PRIVATE")
							case "timeout after dispatch":
							case "canceled after dispatch":
								cancel()
							default:
								t.Fatal("unexpected dispatch")
							}
							return nil
						},
					}
					switch tc.Name {
					case "canceled before publish":
						cancel()
					case "timeout during setup":
						<-ctx.Done()
					case "setup failure":
						return a, errors.New("PRIVATE")
					}
					return a, nil
				}
				err := p.send(ctx, c.Destination, amqp.Publishing{})
				if tc.Outcome == "confirmed" && err != nil || tc.Outcome != "confirmed" && (err == nil ||
					!strings.Contains(err.Error(), tc.Outcome) || strings.Contains(err.Error(), "PRIVATE")) {
					t.Fatalf("expected %s, got %v", tc.Outcome, err)
				}
				if sent != tc.Dispatches || tc.Name != "canceled before setup" && closed != 1 {
					t.Fatalf("unexpected sends %d or closes %d", sent, closed)
				}
				if strings.HasPrefix(tc.Name, "timeout") && (time.Since(start) != p.cfg.Timeout || !errors.Is(err, context.DeadlineExceeded)) {
					t.Fatal("timeout ignored or misreported")
				}
			})
		})
	}
}

func TestPublicationCleanupError(t *testing.T) {
	p := NewPublisher(publisherConfig())
	p.open = func(context.Context, string) (*publication, error) {
		return &publication{close: func(time.Time) error { return errors.New("PRIVATE") }}, errors.New("PRIVATE")
	}
	err := p.send(t.Context(), Destination{}, amqp.Publishing{})
	if err == nil || !strings.Contains(err.Error(), "setup failed") || !strings.Contains(err.Error(), "cleanup failed") ||
		strings.Contains(err.Error(), "PRIVATE") {
		t.Fatalf("lost setup or cleanup error: %v", err)
	}
}

// Model a deadline reached before the context timer callback gets CPU time.
type delayedCancellation struct {
	context.Context
	end time.Time
}

func (c delayedCancellation) Deadline() (time.Time, bool) { return c.end, true }

func TestSendDeadlineBoundary(t *testing.T) {
	for _, stage := range []string{"before setup", "before dispatch", "after dispatch", "returned"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := delayedCancellation{t.Context(), time.Now().Add(time.Second)}
				if stage == "before setup" {
					time.Sleep(time.Second)
				}
				p := NewPublisher(publisherConfig())
				sent, closed := 0, 0
				p.open = func(context.Context, string) (*publication, error) {
					if stage == "before setup" {
						t.Fatal("opened an expired command")
					}
					if stage == "before dispatch" {
						time.Sleep(time.Second)
					}
					confirms := make(chan amqp.Confirmation, 1)
					returns := make(chan amqp.Return, 1)
					return &publication{
						confirms: confirms, returns: returns,
						close: func(time.Time) error { closed++; return nil },
						publish: func(context.Context, string, string, bool, bool, amqp.Publishing) error {
							sent++
							time.Sleep(time.Second)
							if stage == "returned" {
								returns <- amqp.Return{}
							}
							confirms <- amqp.Confirmation{DeliveryTag: 1, Ack: true}
							return nil
						},
					}, nil
				}
				err := p.send(ctx, Destination{}, amqp.Publishing{})
				switch stage {
				case "before setup", "before dispatch":
					if sent != 0 || !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "before dispatch") {
						t.Fatalf("expected canceled command without dispatch, got %v (%d sends)", err, sent)
					}
				case "after dispatch":
					if sent != 1 || !errors.Is(err, errUnknown) || !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("late confirm accepted: %v", err)
					}
				case "returned":
					if sent != 1 || err == nil || !strings.Contains(err.Error(), "unroutable") {
						t.Fatal("return lost at deadline")
					}
				}
				if stage != "before setup" && closed != 1 {
					t.Fatal("expected one cleanup")
				}
			})
		})
	}
}
