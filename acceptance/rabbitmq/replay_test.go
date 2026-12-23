//go:build acceptance

package rabbitmq_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
	"github.com/stepport/stepport-go/rabbitmq"
)

// A replay is invisible in both downstream journals. Count actual requests
// at the HTTP boundary independently of the number of Gherkin steps.
func countRequests(t *testing.T, posts, gets int32) {
	t.Helper()
	target, err := url.Parse(os.Getenv("APP_URL"))
	if err != nil || target.Hostname() != "127.0.0.1" {
		t.Fatal("expected a local payment service")
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = &http.Transport{DisableKeepAlives: true}
	var creates, lookups, other, lastStatus atomic.Int32
	proxy.ModifyResponse = func(resp *http.Response) error {
		lastStatus.Store(int32(resp.StatusCode))
		return nil
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/payments":
			creates.Add(1)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/payments/"):
			lookups.Add(1)
		default:
			other.Add(1)
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Setenv("APP_URL", server.URL)
	t.Cleanup(func() {
		server.Close()
		if creates.Load() != posts || lookups.Load() != gets || other.Load() != 0 {
			t.Errorf("unexpected HTTP counts: creates=%d lookups=%d other=%d lastStatus=%d", creates.Load(), lookups.Load(), other.Load(), lastStatus.Load())
		}
	})
}

type replayCase struct {
	name, scenario       string
	posts, gets, matches int32
	failure              string
}

func TestReplay(t *testing.T) {
	for _, tc := range []replayCase{
		{"P87", "P87", 3, 1, 1, ""},
		{"P88", "P88", 2, 0, 1, ""},
		{"P89", "P89", 2, 0, 2, ""},
		{"P90", "P90", 1, 0, 0, ""},
		{"P91", "P91", 1, 0, 0, ""},
		{"missing", "P90", 1, 0, 0, "missing deliveries"},
		{"unrelated", "P90", 1, 0, 0, "unexpected routes"},
		{"duplicate", "P87", 3, 0, 1, "excess deliveries"},
		{"changed", "P87", 3, 0, 1, "excess deliveries"},
		{"ambiguous", "P89", 2, 0, 2, "ambiguous RabbitMQ delivery"},
	} {
		t.Run(tc.name, func(t *testing.T) { runReplay(t, tc) })
	}
}

func runReplay(t *testing.T, tc replayCase) {
	t.Helper()
	countRequests(t, tc.posts, tc.gets)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	source, err := os.ReadFile("features/replay.feature")
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	zero := strings.Replace(countStep, "equal 1", "equal 0", 1)
	two := strings.Replace(countStep, "equal 1", "equal 2", 1)
	var publisher *amqp.Channel
	switch tc.name {
	case "missing":
		text = strings.Replace(text, zero, countStep, 1)
	case "unrelated":
		publisher = channel(t, "APP")
		text = strings.Replace(text, zero, zero+"\n    And "+strings.Replace(matchStep, "2s", "300ms", 1), 1)
	case "duplicate", "changed":
		publisher = channel(t, "APP")
	case "ambiguous":
		text = strings.Replace(text, two, two+`
    And I save the RabbitMQ observer "authorizations" field "$.body.paymentId" as "firstId"`, 1)
	}

	reference, err := channel(t, "REFERENCE").Consume("payment.reference", "", true, true, false, false, nil)
	if err != nil {
		t.Fatal("reference consumer not ready")
	}
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(httpclient.New(), httpmock.New(), rabbitmq.New(observer(os.Getenv("RABBITMQ_OBSERVER_URL")), events()))
	opts := &godog.Options{Format: "progress", Output: io.Discard, DefaultContext: ctx, Strict: true, Concurrency: 1,
		Tags: "@" + tc.scenario, FeatureContents: []godog.Feature{{Name: "replay.feature", Contents: []byte(text)}}}
	var failure error
	var matches int32
	var started time.Time
	var duplicate <-chan error
	runs, passed := 0, 0
	runner := godog.TestSuite{Name: "replay", Options: opts, ScenarioInitializer: func(sc *godog.ScenarioContext) {
		suite.Register(sc)
		sc.StepContext().Before(func(ctx context.Context, step *godog.Step) (context.Context, error) {
			if step.Text == startStep {
				// Conservative lower bound on readiness. Reject slow runs where
				// the final POST might have fallen outside the measured window.
				started = time.Now()
			}
			return ctx, nil
		})
		sc.StepContext().After(func(ctx context.Context, step *godog.Step, status godog.StepResultStatus, _ error) (context.Context, error) {
			if status != godog.StepPassed {
				return ctx, nil
			}
			passed++
			state, _ := stepport.FromContext(ctx)
			if strings.HasPrefix(step.Text, `I send an HTTP request to "create-payment"`) || step.Text == "I send concurrent HTTP requests" {
				if time.Since(started) >= 2*time.Second {
					return ctx, errors.New("payment actions outside observation window")
				}
			}
			switch step.Text {
			case startStep:
				if tc.name == "unrelated" {
					if err := state.Set("paymentId", uuid.NewString()); err != nil {
						return ctx, err
					}
					return ctx, inject(ctx, publisher, state, "wrongRoute")
				}
			case matchStep:
				// P88 first freezes the only in-window delivery, then
				// verifies its trace against both downstream journals.
				if tc.scenario != "P88" && time.Since(started) >= 2*time.Second {
					return ctx, errors.New("event matched outside observation window")
				}
				d, err := readReference(ctx, reference, state)
				if err != nil {
					return ctx, err
				}
				matches++
				if tc.scenario == "P88" && d.CorrelationId != "left" && d.CorrelationId != "right" {
					return ctx, errors.New("unexpected winning trace")
				}
				if matches == 2 {
					first, _ := state.Get("firstId")
					second, _ := state.Get("paymentId")
					if first == nil || first == second {
						return ctx, errors.New("expected independent payment IDs")
					}
				}
				if publisher != nil {
					duplicate = publishLater(ctx, publisher, reference, d, tc.name == "changed")
				}
			}
			return ctx, nil
		})
		sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
			runs++
			failure = err
			return ctx, nil
		})
	}}
	code := runner.Run()
	if duplicate != nil {
		if err := <-duplicate; err != nil {
			t.Fatal(err)
		}
	}
	if runs != 1 || matches != tc.matches || started.IsZero() {
		t.Fatalf("after %d successful steps, expected %d verified events in one scenario, got %d", passed, tc.matches, matches)
	}
	if tc.failure == "" {
		if code != 0 || failure != nil {
			t.Fatalf("replay verification failed after %d successful steps", passed)
		}
	} else if code == 0 || failure == nil || !strings.Contains(failure.Error(), tc.failure) {
		t.Fatalf("expected a nonzero result reporting %s", tc.failure)
	}
	if failure != nil {
		for _, secret := range []string{"PRIVATE", "amqp://", os.Getenv("PLAYGROUND_TOKEN"), "paymentId\":", "BRL"} {
			if strings.Contains(failure.Error(), secret) {
				t.Fatal("sensitive replay diagnostic")
			}
		}
	}
	select {
	case <-reference:
		t.Fatal("unexpected reference delivery or lost consumer")
	default:
	}
}

// Only the test publisher can synthesize a duplicate. Wait until the first
// event has matched, then deliver another copy while the count is pending.
func publishLater(ctx context.Context, ch *amqp.Channel, copies <-chan amqp.Delivery, d amqp.Delivery, changed bool) <-chan error {
	done := make(chan error, 1)
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
			done <- errors.New("duplicate cancelled")
			return
		case <-time.After(500 * time.Millisecond):
		}
		msg := amqp.Publishing{MessageId: d.MessageId, CorrelationId: d.CorrelationId, ContentType: d.ContentType, Type: d.Type, Headers: d.Headers, Body: d.Body}
		if changed {
			msg.MessageId, msg.CorrelationId = uuid.NewString(), "PRIVATE"
		}
		if ch.PublishWithContext(ctx, d.Exchange, d.RoutingKey, true, false, msg) != nil {
			done <- errors.New("duplicate publish failed")
			return
		}
		select {
		case <-ctx.Done():
			done <- errors.New("duplicate reference timed out")
		case copy, ok := <-copies:
			if !ok || copy.MessageId != msg.MessageId || copy.CorrelationId != msg.CorrelationId {
				done <- errors.New("duplicate reference mismatch")
			}
		}
	}()
	return done
}
