//go:build acceptance

package redis_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	redigo "github.com/gomodule/redigo/redis"
	"github.com/google/uuid"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
	"github.com/stepport/stepport-go/redis"
)

const replayStep = `the Redis record "paymentReplay" for "key" should keep payment "paymentId" and its expiry`

func TestRedisPayment(t *testing.T) {
	cfg := redis.Config{
		Name: "paymentReplay", Addr: os.Getenv("REDIS_ADDR"), RunID: os.Getenv("REDIS_RUN_ID"),
		Password: os.Getenv("REDIS_READER_PASSWORD"),
	}
	fixturePassword := os.Getenv("REDIS_FIXTURE_PASSWORD")
	checkCredentials(t, cfg.Addr, cfg.RunID, cfg.Password, fixturePassword)

	// Keep both verification connections independent of the extension. The
	// fixture account belongs only to the disposable Compose project.
	reader := connect(t, cfg.Addr, "payment_reader", cfg.Password)
	fixture := connect(t, cfg.Addr, "fixture", fixturePassword)
	sentinel := recordKey(uuid.NewString(), uuid.NewString())
	if reply, err := redigo.String(fixture.Do("SET", sentinel, "unrelated", "NX")); err != nil || reply != "OK" {
		t.Fatal("cannot seed unrelated entry")
	}
	for _, outcome := range []string{"P31", "missing", "mismatch", "persistent", "changedExpiry", "lost"} {
		t.Run(outcome, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			before, err := redisTime(ctx, reader)
			if err != nil {
				t.Fatal(err)
			}
			cfg.BeforeCreate = time.UnixMilli(before)
			test := replayCase{reader: reader, fixture: fixture, outcome: outcome, cfg: cfg}
			test.run(t, ctx)
			// StepPort has run scenario cleanup. Leave all records to the
			// isolated server's teardown, including keys with uncertain ownership.
			if value, err := redigo.String(fixture.Do("GET", sentinel)); err != nil || value != "unrelated" {
				t.Error("cleanup changed an unrelated entry")
			}
		})
	}
}

func checkCredentials(t *testing.T, address, runID, readerPassword, fixturePassword string) {
	t.Helper()
	addr, err := netip.ParseAddrPort(address)
	id, idErr := uuid.Parse(runID)
	if err != nil || addr.Addr().String() != "127.0.0.1" || addr.Port() == 0 || idErr != nil ||
		id.String() != runID || readerPassword == "" || fixturePassword == "" || readerPassword == fixturePassword {
		t.Fatal("run scripts/run_redis.py with an isolated Redis primary and separate roles")
	}
}

func connect(t *testing.T, addr, user, password string) redigo.Conn {
	t.Helper()
	conn, err := redigo.DialContext(t.Context(), "tcp", addr,
		redigo.DialUsername(user), redigo.DialPassword(password),
		redigo.DialConnectTimeout(2*time.Second), redigo.DialReadTimeout(2*time.Second),
		redigo.DialWriteTimeout(2*time.Second))
	if err != nil {
		t.Fatal("cannot open Redis verification connection")
	}
	t.Cleanup(func() {
		if conn.Close() != nil {
			t.Error("cannot close Redis verification connection")
		}
	})
	return conn
}

func recordKey(run, key string) string {
	return fmt.Sprintf("playground:%s:idempotency:%x", run, sha256.Sum256([]byte(key)))
}

func redisTime(ctx context.Context, reader redigo.Conn) (int64, error) {
	return serverMillis(redigo.DoContext(reader, ctx, "TIME"))
}

func serverMillis(reply any, err error) (int64, error) {
	parts, err := redigo.Int64s(reply, err)
	if err != nil || len(parts) != 2 || parts[0] <= 0 || parts[1] < 0 || parts[1] >= 1_000_000 {
		return 0, errors.New("cannot sample Redis time")
	}
	return time.Unix(parts[0], parts[1]*1000).UnixMilli(), nil
}

type replayCase struct {
	reader, fixture redigo.Conn
	outcome, key    string
	cfg             redis.Config
	expiry          int64
	verified        int
}

func (c *replayCase) run(t *testing.T, ctx context.Context) {
	t.Helper()
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(httpclient.New(), httpmock.New(), redis.New(c.cfg))
	if suite.Validate() != nil {
		t.Fatal("invalid Redis suite")
	}
	options := &godog.Options{
		Format: "progress", Output: io.Discard, DefaultContext: ctx, Strict: true, Concurrency: 1,
	}
	want, successes := c.outcome, 0
	if c.outcome == "P31" {
		options.Paths, options.Tags = []string{"features"}, "@P31"
	} else {
		// Adverse cases exercise the same step without submitting a payment.
		feature := `Feature: Test a controlled Redis entry
  Scenario: Reject an incorrect record
    Given I generate a UUID as "key"
    And I generate a UUID as "paymentId"
    Then ` + replayStep + "\n"
		if c.outcome == "changedExpiry" || c.outcome == "lost" {
			feature += "    And " + replayStep + "\n"
			successes = 1
			if c.outcome == "lost" {
				want = "missing"
			}
		}
		options.FeatureContents = []godog.Feature{{Name: "failure.feature", Contents: []byte(feature)}}
	}

	var runs int
	var failure error
	runner := godog.TestSuite{
		Name: "redis", Options: options,
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			// Inspect the journals before StepPort removes its own mappings.
			sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
				if err == nil && c.outcome == "P31" {
					return ctx, verifyCalls(ctx)
				}
				return ctx, nil
			})
			suite.Register(sc)
			sc.StepContext().After(c.afterStep)
			sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
				runs++
				failure = err
				return ctx, nil
			})
		},
	}
	status := runner.Run()
	if runs != 1 {
		t.Errorf("expected one scenario, got %d", runs)
	}
	if c.outcome == "P31" {
		if status != 0 || c.verified != 2 {
			t.Error("creation, replay or independent verification failed")
		}
	} else if status == 0 || c.verified != successes || failure == nil ||
		!strings.HasSuffix(failure.Error(), "paymentReplay: "+want) {
		t.Errorf("expected paymentReplay to report %s after %d successful reads", want, successes)
	}
}

func scenarioString(state *stepport.Scenario, name string) string {
	raw, _ := state.Get(name)
	value, _ := raw.(string)
	return value
}

func (c *replayCase) afterStep(ctx context.Context, step *godog.Step, status godog.StepResultStatus, _ error) (context.Context, error) {
	if status != godog.StepPassed {
		return ctx, nil
	}
	state, _ := stepport.FromContext(ctx)
	switch step.Text {
	case `I generate a UUID as "key"`:
		key := scenarioString(state, "key")
		if key == "" || c.key != "" {
			return ctx, errors.New("expected one fresh key")
		}
		c.key = recordKey(c.cfg.RunID, key)
		if v, err := redigo.DoContext(c.reader, ctx, "GET", c.key); err != nil || v != nil {
			return ctx, errors.New("expected an unused Redis key")
		}
	case `I generate a UUID as "paymentId"`:
		if c.outcome != "P31" && c.outcome != "missing" {
			value := scenarioString(state, "paymentId")
			if c.outcome == "mismatch" {
				value = uuid.NewString()
			}
			args := []any{c.key, value, "NX"}
			if c.outcome != "persistent" {
				args = append(args, "PX", 60000)
			}
			if ok, err := redigo.String(redigo.DoContext(c.fixture, ctx, "SET", args...)); err != nil || ok != "OK" {
				return ctx, errors.New("cannot seed adverse case")
			}
		}
	case replayStep:
		return ctx, c.verifyEntry(ctx, state)
	}
	return ctx, nil
}

func (c *replayCase) verifyEntry(ctx context.Context, state *stepport.Scenario) error {
	expected := scenarioString(state, "paymentId")
	value, getErr := redigo.String(redigo.DoContext(c.reader, ctx, "GET", c.key))
	expiry, expiryErr := redigo.Int64(redigo.DoContext(c.reader, ctx, "PEXPIRETIME", c.key))
	now, clockErr := redisTime(ctx, c.reader)
	if getErr != nil || expiryErr != nil || clockErr != nil || value != expected ||
		expiry < c.cfg.BeforeCreate.UnixMilli()+60000 || expiry <= now || expiry > now+60000 ||
		c.verified > 0 && expiry != c.expiry {
		return errors.New("independent payment ID or expiry check failed")
	}
	c.expiry = expiry
	c.verified++
	if c.outcome == "P31" {
		return nil
	}

	// Change only this fixture entry between observations. On the same
	// millisecond as creation, shorten it to avoid exceeding the maximum TTL.
	deadline := now + 60000
	if deadline == expiry {
		deadline--
	}
	if c.outcome == "lost" {
		deadline = 1
	}
	if n, err := redigo.Int(redigo.DoContext(c.fixture, ctx, "PEXPIREAT", c.key, deadline)); err != nil || n != 1 {
		return errors.New("cannot prepare second observation")
	}
	return nil
}

type dependencyCall struct {
	Method, URL, Body string
	Headers           map[string]json.RawMessage
}

// Inspect all calls, including unmatched requests, before the suite cleans up.
func dependencyCalls(ctx context.Context, service string) ([]dependencyCall, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, os.Getenv(service)+"/__admin/requests", nil)
	if err != nil {
		return nil, errors.New("invalid journal endpoint")
	}
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("cannot inspect journal")
	}
	defer func() { _ = res.Body.Close() }()
	var journal struct {
		Requests               []struct{ Request dependencyCall }
		Meta                   struct{ Total *int }
		RequestJournalDisabled *bool
	}
	decoder := json.NewDecoder(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != 200 || decoder.Decode(&journal) != nil || decoder.Decode(new(any)) != io.EOF ||
		journal.RequestJournalDisabled == nil || *journal.RequestJournalDisabled ||
		journal.Requests == nil || journal.Meta.Total == nil || *journal.Meta.Total != len(journal.Requests) {
		return nil, errors.New("incomplete request journal")
	}
	calls := make([]dependencyCall, len(journal.Requests))
	for i, entry := range journal.Requests {
		calls[i] = entry.Request
	}
	return calls, nil
}

func verifyCalls(ctx context.Context) error {
	state, _ := stepport.FromContext(ctx)
	customer := scenarioString(state, "customerId")
	first := scenarioString(state, "firstTrace")
	replay := scenarioString(state, "replayTrace")
	if customer == "" || first == "" || replay == "" || first == replay {
		return errors.New("expected distinct traces")
	}
	for _, service := range []string{"CUSTOMER_URL", "BANK_URL"} {
		calls, err := dependencyCalls(ctx, service)
		if err != nil || len(calls) != 1 {
			return errors.New("expected exactly one request per dependency")
		}
		request := calls[0]
		var trace string
		for name, raw := range request.Headers {
			if strings.EqualFold(name, "Authorization") {
				return errors.New("forwarded credentials")
			}
			if strings.EqualFold(name, "X-Correlation-ID") && (trace != "" || json.Unmarshal(raw, &trace) != nil) {
				return errors.New("invalid correlation header")
			}
		}
		if trace != first {
			return errors.New("expected the first trace")
		}
		if service == "CUSTOMER_URL" {
			if request.Method != "GET" || request.URL != "/customers/"+customer {
				return errors.New("unexpected customer lookup")
			}
		} else {
			var body struct {
				CustomerID, Currency string
				Amount               int64
			}
			if request.Method != "POST" || request.URL != "/authorizations" ||
				json.Unmarshal([]byte(request.Body), &body) != nil || body.CustomerID != customer ||
				body.Amount != 1250 || body.Currency != "BRL" {
				return errors.New("unexpected bank authorization")
			}
		}
	}
	return nil
}
