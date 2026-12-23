//go:build acceptance

package rabbitmq_test

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
	"github.com/stepport/stepport-go/rabbitmq"
)

// Nothing in this test binds the command exchange. Only the independent
// reference queue is provisioned for the stock key.
func TestPublisher(t *testing.T) {
	for _, tc := range []struct{ name, role, key, failure string }{
		{"stock", "COMMAND", stockKey, ""},
		{"unbound", "COMMAND", "stock.unknown.v1", "RabbitMQ command unroutable"},
		{"denied", "OBSERVER", stockKey, "RabbitMQ command permission denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			reference, err := channel(t, "REFERENCE").Consume("payment.command.reference", "", true, true, false, false, nil)
			if err != nil {
				t.Fatal("stock reference unavailable")
			}
			ext := rabbitmq.NewPublisher(rabbitmq.PublisherConfig{URL: os.Getenv("RABBITMQ_" + tc.role + "_URL"), Timeout: 3 * time.Second, CleanupTimeout: time.Second, MaxBodyBytes: 4096}, rabbitmq.Destination{Name: "stock", Exchange: "payment.commands", Key: tc.key})
			suite := stepport.New(stepport.WithConfig("stepport.yaml"))
			suite.Use(httpclient.New(), httpmock.New(), ext)
			const feature = `Feature: Stock reservation
  Scenario: Send to an independent reference queue
    Given I generate a UUID as "commandId"
    And I generate a UUID as "commandTrace"
    When I send a RabbitMQ command to "stock" using "rabbitmq/stock-reserve.json"
`
			opts := &godog.Options{Format: "progress", Output: io.Discard, DefaultContext: ctx, Strict: true, Concurrency: 1,
				FeatureContents: []godog.Feature{{Name: "stock.feature", Contents: []byte(feature)}}}
			var failure error
			var id, trace any
			calls := 0
			runner := godog.TestSuite{Name: "stock", Options: opts, ScenarioInitializer: func(sc *godog.ScenarioContext) {
				suite.Register(sc)
				sc.StepContext().Before(func(ctx context.Context, step *godog.Step) (context.Context, error) {
					if strings.HasPrefix(step.Text, sendPrefix) {
						state, _ := stepport.FromContext(ctx)
						id, _ = state.Get("commandId")
						trace, _ = state.Get("commandTrace")
						calls++
					}
					return ctx, nil
				})
				sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
					failure = err
					return ctx, nil
				})
			}}
			code := runner.Run()
			if calls != 1 || id == nil || trace == nil {
				t.Fatal("expected one stock action")
			}
			checkResult(t, code, failure, tc.failure, calls)
			if tc.failure != "" {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatal("stock reference timed out")
			case d, ok := <-reference:
				var body map[string]any
				if !ok || d.Exchange != "payment.commands" || d.RoutingKey != stockKey || d.Type != stockKey ||
					d.MessageId != id || d.CorrelationId != trace || d.ContentType != "application/json" ||
					d.Headers["zone"] != "north" || d.Headers["revision"] != int64(9007199254740993) ||
					json.Unmarshal(d.Body, &body) != nil || len(body) != 2 || body["sku"] != "book-1" || body["quantity"] != float64(2) {
					t.Fatal("stock reference mismatch")
				}
			}
		})
	}
}
