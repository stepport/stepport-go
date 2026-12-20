package redis

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/gomodule/redigo/redis"
	"github.com/stepport/stepport-go"
)

const (
	step      = `the Redis record "paymentReplay" for "key" should keep payment "paymentId" and its expiry`
	keyID     = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	paymentID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

func config() Config {
	return Config{Name: "paymentReplay", Addr: "localhost:6379", Password: "private",
		RunID: "22222222-2222-4222-8222-222222222222", BeforeCreate: time.Unix(100, 0)}
}

func TestRegistration(t *testing.T) {
	for _, change := range []func(*Config){
		func(cfg *Config) { cfg.Name = "private record" },
		func(cfg *Config) { cfg.Addr = "redis://private@host:6379" },
		func(cfg *Config) { cfg.Addr = "localhost:0" },
		func(cfg *Config) { cfg.Addr = "localhost:65536" },
		func(cfg *Config) { cfg.Password = "" },
		func(cfg *Config) { cfg.RunID = "*" },
		func(cfg *Config) { cfg.RunID = strings.ToUpper(keyID) },
		func(cfg *Config) { cfg.BeforeCreate = time.Time{} },
	} {
		cfg := config()
		change(&cfg)
		s := stepport.New()
		s.Use(New(cfg))
		if err := s.Validate(); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("expected a redacted configuration error")
		}
	}
}

func runFeature(t *testing.T, open connect, feature string) (int, error) {
	t.Helper()
	return runExtension(t, extension{config(), open}, feature)
}

func runExtension(t *testing.T, ext stepport.Extension, feature string) (int, error) {
	t.Helper()
	status, _, err := runScenario(t, t.Context(), ext, feature, nil)
	return status, err
}

func runScenario(t *testing.T, parent context.Context, ext stepport.Extension, feature string, probe func(context.Context), opts ...stepport.Option) (int, context.Context, error) {
	t.Helper()
	s := stepport.New(opts...)
	s.Use(ext)
	var failure error
	var last context.Context
	runner := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			// Observe the snapshot before the suite's cleanup clears it.
			if probe != nil {
				sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
					probe(context.WithoutCancel(ctx))
					return ctx, nil
				})
			}
			s.Register(sc)
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				state, _ := stepport.FromContext(ctx)
				for k, v := range map[string]any{
					"key": keyID, "paymentId": paymentID, "other": config().RunID,
					"bad": "private", "upper": strings.ToUpper(keyID), "number": 42,
				} {
					if err := state.Set(k, v); err != nil {
						return ctx, err
					}
				}
				return ctx, nil
			})
			sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
				failure = errors.Join(failure, err)
				last = ctx
				return ctx, nil
			})
		},
		Options: &godog.Options{
			Strict: true, Output: io.Discard, Format: "progress", Concurrency: 1, DefaultContext: parent,
			FeatureContents: []godog.Feature{{Name: "redis.feature", Contents: []byte("Feature: Check replay\n" + feature)}},
		},
	}
	status := runner.Run()
	return status, last, failure
}

func TestRejectBeforeConnecting(t *testing.T) {
	open := func(context.Context) (redis.Conn, error) {
		t.Error("invalid input reached Redis")
		return nil, errors.New("private")
	}
	for _, text := range []string{
		strings.Replace(step, "paymentReplay", "private", 1),
		strings.Replace(step, "key", "upper", 1),
		strings.Replace(step, "key", "missing", 1),
		strings.Replace(step, "paymentId", "bad", 1),
		strings.Replace(step, "paymentId", "number", 1),
		step + "\n      | private |",
	} {
		status, err := runFeature(t, open, "  Scenario: Reject invalid input\n    Then "+text+"\n")
		if status == 0 || err == nil || strings.Contains(err.Error(), "private") ||
			(!strings.HasSuffix(err.Error(), "invalid bindings") && !strings.HasSuffix(err.Error(), "unregistered Redis record")) {
			t.Fatal("expected a safe binding failure")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := read(ctx, open, "key", "id", 1, 0); err == nil || err.Error() != "cancelled" {
		t.Fatal("expected cancellation before dial")
	}
}

func TestScenarioAndKeyIsolation(t *testing.T) {
	const want = "playground:22222222-2222-4222-8222-222222222222:idempotency:303617b9730210ef3c86c52dc2aecc4dce54aaca6af8c8b0f4ceec9ecc54e57e"
	var connections []*testConn
	expiries := []int64{160000, 160001, 160000, 160002}
	open := func(context.Context) (redis.Conn, error) {
		if len(connections) >= len(expiries) {
			return nil, errors.New("unexpected extra read")
		}
		c := &testConn{response: transaction([]byte(paymentID), expiries[len(connections)], 100005)}
		connections = append(connections, c)
		return c, nil
	}
	other := strings.Replace(step, "key", "other", 1)
	status, err := runFeature(t, open, "  Scenario: Two records\n    Then "+step+"\n    And "+other+
		"\n    And "+step+"\n  Scenario: Fresh lifetime\n    Then "+step+"\n")
	if status != 0 || err != nil || len(connections) != 4 {
		t.Fatal("deadlines must be isolated by scenario and exact key")
	}
	for i, c := range connections {
		if c.closed != 1 || (c.commands[1][1] == want) != (i != 1) {
			t.Fatal("expected one connection per exact derived key")
		}
	}
}

func TestChangedPaymentBinding(t *testing.T) {
	var calls int
	open := func(context.Context) (redis.Conn, error) {
		calls++
		return &testConn{response: transaction([]byte(paymentID), 160000, 100000)}, nil
	}
	status, err := runFeature(t, open, "  Scenario: Changed expectation\n    Then "+step+
		"\n    And "+strings.Replace(step, "paymentId", "other", 1)+"\n")
	if status == 0 || err == nil || !strings.HasSuffix(err.Error(), "paymentReplay: mismatch") || calls != 1 {
		t.Fatal("a different expected payment cannot replace the first observation")
	}
}
