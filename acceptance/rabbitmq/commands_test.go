//go:build acceptance

package rabbitmq_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/google/uuid"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
)

const (
	stockKey     = "stock.reserve.v1"
	sendPrefix   = "I send a RabbitMQ command"
	evidenceStep = `I send an HTTP request to "get-command"`
	lookupStep   = `I send an HTTP request to "get-event-payment"`
)

type commandCase struct {
	name, tag     string
	sends, writes int
	failure       string
}

func TestRefunds(t *testing.T) {
	for _, tc := range []commandCase{
		{"P92", "P92", 1, 2, ""},
		{"P93", "P93", 4, 1, ""},
		{"P94", "P94", 1, 1, ""},
		{"P95", "P95", 1, 2, ""},
		{"P96", "P96", 1, 1, ""},
		{"P97", "P97", 2, 2, ""},
		{"P98", "P98", 1, 1, ""},
		{"ineffective", "P92", 1, 1, "payment still authorized"},
		{"extraEffect", "P92", 1, 1, "$.effects"},
		{"wrongReason", "P96", 1, 1, "no matching event"},
		{"missingBinding", "P96", 1, 1, "no deliveries"},
		{"runaway", "P97", 1, 2, "$.attempts"},
	} {
		t.Run(tc.name, func(t *testing.T) { runRefund(t, tc) })
	}
}

// Count actual writes independently. Two negative controls corrupt only
// the response to the final evidence GET, leaving the worker untouched.
func guardWrites(t *testing.T, tc commandCase) {
	t.Helper()
	target, err := url.Parse(os.Getenv("APP_URL"))
	if err != nil || target.Hostname() != "127.0.0.1" {
		t.Fatal("expected a loopback service")
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = &http.Transport{DisableKeepAlives: true}
	var writes atomic.Int32
	proxy.ModifyResponse = func(r *http.Response) error {
		if r.Request.Method != "GET" || !strings.HasPrefix(r.Request.URL.Path, "/test/rabbitmq/") || r.StatusCode != 200 || (tc.name != "extraEffect" && tc.name != "runaway") {
			return nil
		}
		defer func(body io.ReadCloser) { _ = body.Close() }(r.Body)
		var record map[string]any
		if json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&record) != nil {
			return errors.New("invalid worker record")
		}
		if tc.name == "extraEffect" {
			record["effects"] = 2
		} else {
			attempts, ok := record["attempts"].([]any)
			if !ok || len(attempts) != 2 {
				return errors.New("expected two genuine worker attempts")
			}
			record["attempts"] = append(attempts, map[string]any{"sequence": 3, "redelivered": true, "result": "RETRY"})
		}
		data, err := json.Marshal(record)
		if err != nil {
			return err
		}
		r.Body = io.NopCloser(strings.NewReader(string(data)))
		r.ContentLength = int64(len(data))
		r.Header.Set("Content-Length", strconv.Itoa(len(data)))
		return nil
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writes.Add(1)
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Setenv("APP_URL", server.URL)
	t.Cleanup(func() {
		server.Close()
		if int(writes.Load()) != tc.writes {
			t.Errorf("expected %d HTTP writes, got %d", tc.writes, writes.Load())
		}
	})
}

// Only GET may run inside Eventually. Read from the service directly, then
// let the ordinary HTTP steps independently check the complete response.
func waitForRead(ctx context.Context, s *stepport.Scenario, origin string, attempts int) error {
	idName, path, token := "commandId", "/test/rabbitmq/commands/", "PLAYGROUND_RABBITMQ_TEST_TOKEN"
	if attempts == 0 {
		idName, path, token = "eventPaymentId", "/payments/", "PLAYGROUND_TOKEN"
	}
	raw, _ := s.Get(idName)
	id, ok := raw.(string)
	if !ok || uuid.Validate(id) != nil {
		return errors.New("missing scoped UUID")
	}
	req, err := http.NewRequest(http.MethodGet, origin+path+id, nil)
	if err != nil {
		return errors.New("invalid lookup address")
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv(token))
	req.Header.Set("X-Correlation-ID", uuid.NewString())
	client := &http.Client{Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	return s.Eventually(ctx, 2*time.Second, func(read context.Context) error {
		resp, err := client.Do(req.Clone(read))
		if err != nil {
			return errors.New("scoped GET failed")
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode == 404 && attempts > 0 {
			return stepport.Pending(errors.New("missing command record"))
		}
		var record struct {
			ID, CommandID, Status string
			Attempts              []json.RawMessage
		}
		if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&record) != nil {
			return errors.New("invalid scoped response")
		}
		if attempts > 0 {
			if record.CommandID != id {
				return errors.New("unrelated command record")
			}
			if len(record.Attempts) < attempts {
				return stepport.Pending(errors.New("incomplete worker attempts"))
			}
			return nil
		}
		if record.ID != id {
			return errors.New("unrelated payment")
		}
		switch record.Status {
		case "AUTHORIZED":
			return stepport.Pending(errors.New("payment still authorized"))
		case "REFUNDED":
			return nil
		default:
			return errors.New("unexpected payment state")
		}
	})
}

func runRefund(t *testing.T, tc commandCase) {
	t.Helper()
	origin := os.Getenv("APP_URL")
	guardWrites(t, tc)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	file := "refund.feature"
	if tc.tag == "P94" {
		file = "ineligible.feature"
	}
	source, err := os.ReadFile("features/" + file)
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	key, dead := "payment.refund.v1", deadLetters()
	switch tc.name {
	case "ineffective":
		key = stockKey
	case "wrongReason":
		text = strings.Replace(text, "rejected-version.json", "wrong-reason.json", 1)
	case "missingBinding":
		dead.Key = "payment.unbound.v1"
	}
	ext := sender(os.Getenv("RABBITMQ_COMMAND_URL"), key).WithObserver(observer(os.Getenv("RABBITMQ_OBSERVER_URL")), events(), dead)
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(httpclient.New(), httpmock.New(), ext)
	if suite.Validate() != nil {
		t.Fatal("invalid command suite")
	}
	opts := &godog.Options{Format: "progress", Output: io.Discard, DefaultContext: ctx, Strict: true, Concurrency: 1, Tags: "@" + tc.tag,
		FeatureContents: []godog.Feature{{Name: file, Contents: []byte(text)}}}
	var failure error
	runs, sends, passed := 0, 0, 0
	var armed time.Time
	runner := godog.TestSuite{Name: "refund", Options: opts, ScenarioInitializer: func(sc *godog.ScenarioContext) {
		suite.Register(sc)
		sc.StepContext().Before(func(ctx context.Context, step *godog.Step) (context.Context, error) {
			// Godog invokes before-step hooks for skipped steps after failure.
			if runs != 0 {
				return ctx, nil
			}
			state, _ := stepport.FromContext(ctx)
			switch step.Text {
			case `I start the RabbitMQ observer "dead"`:
				armed = time.Now()
			case lookupStep:
				if tc.tag == "P92" || tc.tag == "P93" || tc.tag == "P95" || tc.tag == "P97" && sends == 2 {
					return ctx, waitForRead(ctx, state, origin, 0)
				}
			case evidenceStep:
				attempts := 1
				switch {
				case tc.tag == "P93" && sends <= 3:
					attempts = sends
				case tc.tag == "P95" || tc.tag == "P97" && sends == 1:
					attempts = 2
				}
				return ctx, waitForRead(ctx, state, origin, attempts)
			}
			return ctx, nil
		})
		sc.StepContext().After(func(ctx context.Context, step *godog.Step, status godog.StepResultStatus, _ error) (context.Context, error) {
			if status == godog.StepPassed {
				passed++
				if strings.HasPrefix(step.Text, sendPrefix) {
					sends++
				}
				if tc.tag == "P95" && strings.Contains(step.Text, "redelivered.json") && (armed.IsZero() || time.Since(armed) >= 2*time.Second) {
					return ctx, errors.New("worker evidence outside dead-letter observation window")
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
	if runs != 1 || sends != tc.sends {
		t.Fatalf("after %d steps, expected one run and %d confirms, got %d and %d", passed, tc.sends, runs, sends)
	}
	checkResult(t, code, failure, tc.failure, passed)
}

func checkResult(t *testing.T, code int, failure error, want string, passed int) {
	t.Helper()
	if failure != nil {
		for _, secret := range []string{"PRIVATE", "amqp://", os.Getenv("PLAYGROUND_TOKEN"), os.Getenv("PLAYGROUND_RABBITMQ_TEST_TOKEN"), "paymentId\":", "BRL", "book-1"} {
			if secret != "" && strings.Contains(failure.Error(), secret) {
				t.Fatal("sensitive command diagnostic")
			}
		}
	}
	if want == "" {
		if code != 0 || failure != nil {
			t.Fatalf("command verification failed after %d steps", passed)
		}
	} else if code == 0 || failure == nil || !strings.Contains(failure.Error(), want) {
		t.Fatalf("expected failure reporting %s after %d steps", want, passed)
	}
}
