//go:build acceptance

package rabbitmq_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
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

const (
	startStep = `I start the RabbitMQ observer "authorizations"`
	countStep = `the RabbitMQ observer "authorizations" delivery count over "2s" should equal 1`
	matchStep = `the RabbitMQ observer "authorizations" should receive an event matching "rabbitmq/authorized.json" within "2s"`
)

// The runner supplies isolated, loopback-only credentials. Neither the
// reference subscriber nor the test publisher uses the observer's account.
func channel(t *testing.T, role string) *amqp.Channel {
	t.Helper()
	conn, err := amqp.Dial(os.Getenv("RABBITMQ_" + role + "_URL"))
	if err != nil {
		t.Fatal("cannot connect independent RabbitMQ client")
	}
	t.Cleanup(func() {
		if err := conn.CloseDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Error("independent client cleanup failed")
		}
	})
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal("cannot open independent RabbitMQ channel")
	}
	return ch
}

func TestPaymentEvents(t *testing.T) {
	for _, name := range []string{"P86", "wrongRoute", "wrongTrace", "wrongPayload", "notReady", "late"} {
		t.Run(name, func(t *testing.T) { run(t, name) })
	}
}

// Run in another Compose project with no reference binding or observer.
// The runner also requires the service's mandatory return for this request.
func TestNoBinding(t *testing.T) { run(t, "unroutable") }

func run(t *testing.T, name string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	feature, err := os.ReadFile("features/payment.feature")
	if err != nil {
		t.Fatal(err)
	}
	text := string(feature)
	if strings.Count(text, startStep) != 1 || strings.Count(text, matchStep) != 1 ||
		strings.Count(text, countStep) != 1 || strings.Index(text, startStep) > strings.Index(text, "When I send") {
		t.Fatal("P86 must arm one observer before the request")
	}
	var reference <-chan amqp.Delivery
	var publisher *amqp.Channel
	binding := events()
	want := ""
	switch name {
	case "P86":
		reference, err = channel(t, "REFERENCE").Consume("payment.reference", "", true, false, false, false, nil)
		if err != nil {
			t.Fatal("reference consumer not ready")
		}
	case "unroutable", "late":
		text = strings.Replace(text, "    And "+startStep, "", 1)
		suffix := ""
		if name == "late" {
			// The service publishes synchronously. Binding after the HTTP response
			// cannot recover the event, even with the reference queue present.
			suffix = "    And " + startStep + "\n    And " + strings.Replace(matchStep, "2s", "200ms", 1)
			want = "no deliveries"
		}
		text, _, _ = strings.Cut(text, "    And "+matchStep)
		text += suffix
	default:
		text = `Feature: Controlled event
 Scenario: Reject invalid evidence
    Given I generate a UUID as "trace"
    And I generate a UUID as "paymentId"
    And ` + startStep + "\n    Then " + strings.Replace(matchStep, "2s", "400ms", 1)
		want = "no matching event"
		if name == "wrongRoute" {
			want = "unexpected routes"
		}
		if name == "notReady" {
			binding.Exchange = "unavailable.events"
			want = "binding"
		} else {
			publisher = channel(t, "APP")
		}
	}
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(httpclient.New(), httpmock.New())
	if name != "unroutable" {
		suite.Use(rabbitmq.New(observer(os.Getenv("RABBITMQ_OBSERVER_URL")), binding))
	}
	if suite.Validate() != nil {
		t.Fatal("invalid RabbitMQ suite")
	}
	opts := &godog.Options{Format: "progress", Output: io.Discard, DefaultContext: ctx, Strict: true, Concurrency: 1,
		FeatureContents: []godog.Feature{{Name: "payment.feature", Contents: []byte(text)}}}
	var failure error
	runs, actions := 0, 0
	verified := false
	runner := godog.TestSuite{Name: "rabbitmq", Options: opts, ScenarioInitializer: func(sc *godog.ScenarioContext) {
		suite.Register(sc)
		sc.StepContext().After(func(ctx context.Context, step *godog.Step, status godog.StepResultStatus, _ error) (context.Context, error) {
			if status != godog.StepPassed {
				return ctx, nil
			}
			state, _ := stepport.FromContext(ctx)
			if strings.HasPrefix(step.Text, "I send an HTTP request") {
				actions++
			}
			if step.Text == startStep && publisher != nil {
				actions++
				return ctx, inject(ctx, publisher, state, name)
			}
			if step.Text == matchStep && reference != nil {
				if _, err := readReference(ctx, reference, state); err != nil {
					return ctx, err
				}
				verified = true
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
	expectedActions := 1
	if name == "P86" {
		expectedActions = 2 // creation and lookup by the captured event field
	}
	if name == "notReady" {
		expectedActions = 0
	}
	if runs != 1 || actions != expectedActions {
		t.Fatal("unexpected number of scenarios or triggers")
	}
	if want == "" {
		if code != 0 || failure != nil || name == "P86" && !verified {
			t.Fatal("payment or independent authorization verification failed")
		}
		return
	}
	if code == 0 || failure == nil || !strings.Contains(failure.Error(), want) {
		t.Fatalf("expected a nonzero result reporting %s", want)
	}
	for _, secret := range []string{"PRIVATE", "amqp://", os.Getenv("PLAYGROUND_TOKEN"), "paymentId\":", "BRL"} {
		if strings.Contains(failure.Error(), secret) {
			t.Fatal("sensitive diagnostic")
		}
	}
}

func inject(ctx context.Context, ch *amqp.Channel, s *stepport.Scenario, name string) error {
	trace, _ := s.Get("trace")
	id, _ := s.Get("paymentId")
	key := events().Key
	amount := 1250
	if name == "wrongRoute" {
		key = events().AdditionalKeys[0]
	}
	if name == "wrongTrace" {
		trace = "PRIVATE"
	}
	if name == "wrongPayload" {
		amount = 1251
	}
	body, err := json.Marshal(map[string]any{"paymentId": id, "currency": "BRL", "amount": amount, "status": "AUTHORIZED"})
	if err != nil {
		return errors.New("invalid control body")
	}
	msg := amqp.Publishing{MessageId: uuid.NewString(), CorrelationId: trace.(string), ContentType: "application/json", Type: events().Key,
		Headers: amqp.Table{"schemaVersion": int32(1)}, Body: body}
	if ch.PublishWithContext(ctx, events().Exchange, key, true, false, msg) != nil {
		return errors.New("failed to inject control event")
	}
	return nil
}

func readReference(ctx context.Context, reference <-chan amqp.Delivery, s *stepport.Scenario) (amqp.Delivery, error) {
	select {
	case <-ctx.Done():
		return amqp.Delivery{}, errors.New("no independent authorization")
	case msg, ok := <-reference:
		trace, _ := s.Get("trace")
		id, _ := s.Get("paymentId")
		messageID, err := uuid.Parse(msg.MessageId)
		if !ok || err != nil || messageID.String() != msg.MessageId || msg.MessageId == id || msg.MessageId == trace ||
			msg.Exchange != "payment.events" || msg.RoutingKey != "payment.authorized.v1" || msg.Type != msg.RoutingKey ||
			msg.ContentType != "application/json" || msg.CorrelationId != trace || msg.Headers["schemaVersion"] != int32(1) {
			return amqp.Delivery{}, errors.New("independent event metadata mismatch")
		}
		var body map[string]any
		if json.Unmarshal(msg.Body, &body) != nil || len(body) != 4 || body["paymentId"] != id || body["amount"] != float64(1250) || body["currency"] != "BRL" || body["status"] != "AUTHORIZED" {
			return amqp.Delivery{}, errors.New("independent event payload mismatch")
		}
		return msg, nil
	}
}
