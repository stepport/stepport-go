package warehouse_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/rabbitmq"
)

func stockSuite(readOnly bool, f fault) *stepport.Suite {
	cfg := rabbitmq.Config{
		URL: os.Getenv("RABBITMQ_OBSERVER_URL"), SetupTimeout: 3 * time.Second,
		CleanupTimeout: 2 * time.Second, MaxWait: 3 * time.Second,
		MaxDeliveries: 8, MaxBodyBytes: 4096, MaxTotalBytes: 65536,
	}
	stock := rabbitmq.Binding{Name: "stock", Exchange: "warehouse.events", Key: "stock.changed.v1"}
	extension := rabbitmq.New(cfg, stock)
	path := "features/observe.feature"
	if !readOnly {
		publisher := rabbitmq.NewPublisher(rabbitmq.PublisherConfig{
			URL: os.Getenv("RABBITMQ_COMMAND_URL"), Timeout: 3 * time.Second, CleanupTimeout: 2 * time.Second, MaxBodyBytes: 4096,
		}, rabbitmq.Destination{Name: "reservations", Exchange: "warehouse.commands", Key: f.route()})
		extension = publisher.WithObserver(cfg, stock)
		path = "features/reserve.feature"
	}
	s := stepport.New(stepport.WithConfig("stepport.yaml"), stepport.WithPaths(path))
	s.Use(httpclient.New(), extension)
	return s
}

func TestWarehouse(t *testing.T) {
	t.Run("crossScope", denyOtherScope)
	t.Run("observerOnly", func(t *testing.T) {
		w := start(t, "")
		t.Setenv("RABBITMQ_COMMAND_URL", "")
		s := stockSuite(true, "")
		if _, err := s.Match(`I send a RabbitMQ command to "reservations" using "reserve.json"`); !errors.Is(err, stepport.ErrUndefined) {
			t.Fatal("read-only suite registered a command")
		}
		s.Run(t)
		w.checkAttempts(t, 0)
	})
	t.Run("standalone", func(t *testing.T) {
		w := start(t, "")
		stockSuite(false, "").Run(t)
		w.checkAttempts(t, 1)
	})
	t.Run("cancel", func(t *testing.T) {
		w := start(t, "")
		w.runGodog(t, "incomplete observation", true)
		w.checkAttempts(t, 0)
	})
	for _, tc := range []struct {
		name, direct string
		fault        fault
		reason       string
		attempts     int32
	}{
		{"existing", "direct", "", "", 1},
		{"wrongCorrelation", "directWrongCorrelation", wrongCorrelation, "no matching event", 0},
		{"lateDuplicate", "directLateDuplicate", lateDuplicate, "excess deliveries", 0},
		{"unroutable", "directUnroutable", unroutable, "RabbitMQ command unroutable", 0},
		{"noEffect", "directNoEffect", noEffect, "expected HTTP status 200, got 404", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := start(t, tc.fault)
			w.runGodog(t, tc.reason, false)
			w.checkAttempts(t, tc.attempts)
		})
		t.Run(tc.direct, func(t *testing.T) {
			w := start(t, tc.fault)
			w.runDirect(t)
			w.checkAttempts(t, tc.attempts)
		})
	}
}

// The existing Godog runner owns its options and the fault injection hooks.
// Keep the XML in memory. Never print raw reports, even if a control fails.
func (w *warehouse) runGodog(t *testing.T, want string, interrupt bool) {
	t.Helper()
	suite := stockSuite(interrupt, w.fault)
	if suite.Validate() != nil {
		t.Fatal("invalid stock suite")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	var report bytes.Buffer
	var armed, confirmed, repeated bool
	var timer *time.Timer
	runner := godog.TestSuite{
		Name: "warehouse",
		Options: &godog.Options{Format: "junit", Output: &report, NoColors: true, Strict: true, Concurrency: 1,
			DefaultContext: ctx, Paths: []string{"features/reserve.feature"}},
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			suite.Register(sc)
			sc.StepContext().Before(func(ctx context.Context, step *godog.Step) (context.Context, error) {
				if interrupt && strings.Contains(step.Text, " delivery count over ") {
					timer = time.AfterFunc(50*time.Millisecond, cancel)
				}
				return ctx, nil
			})
			sc.StepContext().After(func(ctx context.Context, step *godog.Step, status godog.StepResultStatus, _ error) (context.Context, error) {
				if status != godog.StepPassed {
					return ctx, nil
				}
				switch {
				case strings.HasPrefix(step.Text, "I start the RabbitMQ observer"):
					armed = true
				case w.fault == lateDuplicate && strings.Contains(step.Text, "should receive an event"):
					if err := w.replay(ctx); err != nil {
						return ctx, err
					}
					repeated = true
				case strings.HasPrefix(step.Text, "I send a RabbitMQ command"):
					confirmed = true
				}
				return ctx, nil
			})
		},
	}
	if interrupt {
		// An interrupted empty window must never prove absence.
		runner.Options.Paths = nil
		runner.Options.FeatureContents = []godog.Feature{{Name: "cancel.feature", Contents: []byte(`Feature: Cancel a pending observation
  Scenario: Interrupt a count after readiness
    Given I start the RabbitMQ observer "stock"
    Then the RabbitMQ observer "stock" delivery count over "2s" should equal 0
`)}}
	}
	status := runner.Run()
	if interrupt && (timer == nil || timer.Stop() || ctx.Err() != context.Canceled) {
		t.Fatal("expected interrupted count")
	}
	if !armed || confirmed != (!interrupt && (w.fault == "" || w.fault == noEffect)) || repeated != (w.fault == lateDuplicate) {
		t.Fatal("unexpected warehouse actions")
	}
	verifyJUnit(t, report.Bytes(), status, want)
}

func verifyJUnit(t *testing.T, data []byte, status int, want string) {
	t.Helper()
	secrets := []string{"amqp://", "PRIVATE-SKU", "PRIVATE-ORIGIN", "PRIVATE-BATCH"}
	for _, role := range []string{"COMMAND", "OBSERVER", "APP"} {
		u, err := url.Parse(os.Getenv("RABBITMQ_" + role + "_URL"))
		if err != nil || u.User == nil {
			t.Fatal("missing warehouse credentials")
		}
		password, _ := u.User.Password()
		secrets = append(secrets, password)
	}
	for _, key := range secrets {
		if key == "" || bytes.Contains(data, []byte(key)) {
			t.Fatal("private data in JUnit")
		}
	}
	var report struct {
		Tests    int `xml:"tests,attr"`
		Failures int `xml:"failures,attr"`
		Errors   int `xml:"errors,attr"`
		Cases    []struct {
			Status  string `xml:"status,attr"`
			Failure *struct {
				Message string `xml:"message,attr"`
			} `xml:"failure"`
		} `xml:"testsuite>testcase"`
	}
	if xml.Unmarshal(data, &report) != nil || report.Tests != 1 || report.Errors != 0 || len(report.Cases) != 1 {
		t.Fatal("invalid JUnit report")
	}
	result := report.Cases[0]
	if want == "" {
		if status != 0 || report.Failures != 0 || result.Status != "passed" || result.Failure != nil {
			t.Fatal("warehouse suite failed")
		}
	} else if status == 0 || report.Failures != 1 || result.Status != "failed" || result.Failure == nil || !strings.Contains(result.Failure.Message, want) {
		t.Fatalf("expected one failure reporting %s", want)
	}
}
