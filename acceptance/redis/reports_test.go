//go:build acceptance

package redis_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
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

const (
	reportAbsent  = `the Redis record "reportResult" for "reportId" should be absent`
	reportPresent = `the Redis record "reportResult" for "reportId" should be present`
	reportMatch   = `the Redis record "reportResult" for "reportId" should match "redis/report.json"`
	waitAbsent    = reportAbsent + ` within "3s"`
	waitPresent   = reportPresent + ` within "3s"`
	waitMatch     = reportMatch + ` within "3s"`
)

func TestRedisReports(t *testing.T) {
	cfg := redis.Reader{
		Addr: os.Getenv("REDIS_ADDR"), Username: "report_reader", Password: os.Getenv("REDIS_READER_PASSWORD"),
	}
	runID, password := os.Getenv("REDIS_RUN_ID"), os.Getenv("REDIS_FIXTURE_PASSWORD")
	checkCredentials(t, cfg.Addr, runID, cfg.Password, password)
	reader := connect(t, cfg.Addr, cfg.Username, cfg.Password)
	fixture := connect(t, cfg.Addr, "fixture", password)
	sentinel := reportRecord(uuid.NewString()).Prefix + uuid.NewString()
	if reply, err := redigo.String(fixture.Do("SET", sentinel, "unrelated", "NX")); err != nil || reply != "OK" {
		t.Fatal("cannot seed unrelated report")
	}

	for _, tc := range []struct {
		name, failure string
	}{
		{"P78", ""}, {"P79", ""}, {"P80", ""}, {"P81", ""}, {"P84", ""},
		{"waitWrongID", "mismatch"}, {"waitRecomputed", "mismatch"}, {"waitMissing", "missing"},
		{"wrongID", "redis.match: reportResult: mismatch"},
		{"wrongCount", "redis.match: reportResult: mismatch"},
		{"changedExpiry", "redis.match: reportResult: changedExpiry"},
		{"wrongType", "redis.match: reportResult: wrongType"},
		{"denied", "redis.absent: reportResult: unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			c := reportCase{name: tc.name, record: reportRecord(runID), reader: reader, fixture: fixture}
			if strings.HasPrefix(tc.name, "wait") {
				// Keep the real service result intact. Only the extension sees
				// this run's independent control key, populated after release.
				c.control = c.record.Prefix + uuid.NewString()
				c.record.Key = func(string) string { return c.control }
			}
			if tc.name == "denied" {
				// Valid reader, valid definition, foreign run. A denied read is not absence.
				c.record = reportRecord(uuid.NewString())
			}
			if tc.name != "P79" && !c.waitScenario() {
				before, err := redisTime(ctx, reader)
				if err != nil {
					t.Fatal(err)
				}
				c.before, c.record.BeforeCreate = before, time.UnixMilli(before)
			}
			c.run(t, ctx, cfg, tc.failure)
			if c.waitScenario() {
				var live []json.RawMessage
				if paymentRequest(ctx, http.MethodGet, "", http.StatusOK, &live) != nil || len(live) != 0 {
					t.Error("payment cleanup failed after report wait")
				}
			}
			if value, err := redigo.String(fixture.Do("GET", sentinel)); err != nil || value != "unrelated" {
				t.Error("cleanup changed an unrelated report")
			}
		})
	}
}

type reportCase struct {
	name, id, other string
	control         string
	record          redis.Record
	reader, fixture redigo.Conn
	payments        []string
	before, expiry  int64
	observations    []string
}

func (c *reportCase) waitScenario() bool {
	return c.name == "P84" || c.control != ""
}

func (c *reportCase) run(t *testing.T, ctx context.Context, cfg redis.Reader, want string) {
	t.Helper()
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(httpclient.New(), httpmock.New(), redis.NewRecords(cfg, c.record))
	if suite.Validate() != nil {
		t.Fatal("invalid report suite")
	}
	var output bytes.Buffer
	options := &godog.Options{
		Format: "progress", Output: &output, NoColors: true, DefaultContext: ctx, Strict: true, Concurrency: 1,
	}
	successes := 0
	if c.waitScenario() {
		options.Paths, options.Tags = []string{"features/reports.feature"}, "@P84"
	} else if want == "" {
		options.Paths, options.Tags = []string{"features/reports.feature"}, "@"+c.name
	} else {
		feature := `Feature: Controlled report records
  Scenario: Reject incorrect evidence
    Given I generate a UUID as "reportId"
`
		switch c.name {
		case "denied":
			feature += "    Then " + reportAbsent + "\n"
		case "wrongType":
			feature += "    Then " + reportMatch + "\n"
		default:
			feature += "    Then " + reportMatch + "\n    And " + reportMatch + "\n"
			successes = 1
		}
		options.FeatureContents = []godog.Feature{{Name: "control.feature", Contents: []byte(feature)}}
	}

	var runs int
	var failure error
	var verification error
	runner := godog.TestSuite{
		Name: "redis-reports", Options: options,
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			if c.waitScenario() {
				sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
					verification = c.verifyWait(ctx)
					return ctx, nil
				})
			}
			suite.Register(sc)
			sc.StepContext().After(c.afterStep)
			sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
				runs++
				failure = err
				if err == nil && want == "" {
					return ctx, c.verifyHistory(ctx)
				}
				return ctx, nil
			})
		},
	}
	status := runner.Run()
	if runs != 1 {
		t.Errorf("expected one report scenario, got %d", runs)
	}
	for _, secret := range []string{
		cfg.Addr, cfg.Password, os.Getenv("REDIS_FIXTURE_PASSWORD"), os.Getenv("PLAYGROUND_TOKEN"),
		os.Getenv("REDIS_RUN_ID"), c.record.Prefix, c.control, c.id, c.other, `"count":`, "NOPERM", "WRONGTYPE",
	} {
		if secret != "" && strings.Contains(output.String(), secret) {
			t.Fatal("report diagnostics exposed private data")
		}
	}
	if failure != nil && strings.HasSuffix(failure.Error(), "reportResult: clockReversed") {
		t.Fatal("Redis TIME precedes the reference sample (clockReversed), check the primary clock")
	}
	if verification != nil {
		t.Error(verification)
	}
	if c.control != "" {
		if status == 0 || failure == nil || !strings.HasPrefix(failure.Error(), "redis.waitMatch: reportResult: storage wait elapsed ") ||
			!strings.Contains(failure.Error(), "checks): context deadline exceeded") ||
			!strings.HasSuffix(failure.Error(), "last difference: "+want) || !strings.Contains(output.String(), failure.Error()) {
			t.Errorf("expected a timed out report wait with last difference %s", want)
		}
	} else if want == "" {
		if status != 0 || failure != nil {
			t.Errorf("report scenario or independent verification failed after %d payments and %d Redis checks", len(c.payments), len(c.observations))
		}
	} else if status == 0 || failure == nil || failure.Error() != want ||
		!strings.Contains(output.String(), want) || len(c.observations) != successes {
		t.Errorf("expected %s after %d successful report observations", want, successes)
	}
}

func (c *reportCase) afterStep(ctx context.Context, step *godog.Step, status godog.StepResultStatus, _ error) (context.Context, error) {
	if status != godog.StepPassed {
		return ctx, nil
	}
	state, _ := stepport.FromContext(ctx)
	switch step.Text {
	case `I generate a UUID as "reportId"`:
		c.id = scenarioString(state, "reportId")
		return ctx, c.seedControl(ctx)
	case `I save the HTTP response field "$.id" as "reportId"`:
		if c.id != "" {
			return ctx, errors.New("report identity was replaced")
		}
		c.id = scenarioString(state, "reportId")
	case `I send an HTTP request to "PUT /reports/${reportId}"`:
		if c.control != "" {
			return ctx, c.seedWaitControl(ctx, state)
		}
	case reportAbsent, reportPresent, reportMatch, waitAbsent, waitMatch, waitPresent:
		if c.id == "" || c.id != scenarioString(state, "reportId") {
			return ctx, errors.New("missing original report identity")
		}
		if err := c.verifyRecord(ctx, step.Text == reportAbsent || step.Text == waitAbsent); err != nil {
			return ctx, err
		}
		c.observations = append(c.observations, fmt.Sprintf("%d %s", len(httpclient.History(ctx)), step.Text))
		return ctx, c.changeControl(ctx)
	default:
		for _, name := range []string{"firstPayment", "secondPayment", "thirdPayment"} {
			if step.Text == `I save the HTTP response field "$.id" as "`+name+`"` {
				return ctx, c.trackPayment(ctx, state, name)
			}
		}
	}
	return ctx, nil
}

// Use a fixture account outside the assertion. Never overwrite a service key.
func (c *reportCase) seedWaitControl(ctx context.Context, state *stepport.Scenario) error {
	if c.name == "waitMissing" {
		return nil
	}
	id, count := c.id, 3
	if c.name == "waitWrongID" {
		c.other = uuid.NewString()
		id, count = c.other, 2
	}
	value := fmt.Sprintf(controlJSON, id, count)
	reply, err := redigo.String(redigo.DoContext(c.fixture, ctx, "SET", c.control, value, "NX", "PX", 120000))
	if err != nil || reply != "OK" {
		return errors.New("cannot seed report wait control")
	}
	state.Cleanup(func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if n, err := redigo.Int(redigo.DoContext(c.fixture, ctx, "PEXPIREAT", c.control, 1)); err != nil || n != 1 {
			return errors.New("cannot remove report wait control")
		}
		return nil
	})
	return nil
}

// Check actions even when a failed assertion skips the remaining Gherkin.
func (c *reportCase) verifyWait(ctx context.Context) error {
	if err := c.verifyHistory(ctx); err != nil {
		return err
	}
	s, _ := stepport.FromContext(ctx)
	id, saved := s.Get("cachedReportId")
	if c.id == "" || saved != (c.control == "") || saved && id != c.id {
		return errors.New("invalid report capture or partial update")
	}
	customer := scenarioString(s, "customerId")
	customers, err := dependencyCalls(ctx, "CUSTOMER_URL")
	if err != nil || len(customers) != 3 {
		return errors.New("unexpected number of customer calls")
	}
	for _, req := range customers {
		if req.Method != "GET" || req.URL != "/customers/"+customer {
			return errors.New("unexpected customer lookup")
		}
	}
	bank, err := dependencyCalls(ctx, "BANK_URL")
	if err != nil || len(bank) != 3 {
		return errors.New("unexpected number of bank calls")
	}
	for _, req := range bank {
		var body struct {
			CustomerID, Currency string
			Amount               int
		}
		if req.Method != "POST" || req.URL != "/authorizations" || json.Unmarshal([]byte(req.Body), &body) != nil ||
			body.CustomerID != customer || body.Amount != 1250 || body.Currency != "BRL" {
			return errors.New("unexpected authorization")
		}
	}
	return nil
}

// Polling contributes only its terminal GET to History. Check the complete
// sequence and the position of each Redis assertion between HTTP actions.
func (c *reportCase) verifyHistory(ctx context.Context) error {
	want := []string{"POST 201", "POST 201", "POST 202", "GET 200"}
	var reads []string
	switch c.name {
	case "P78":
		reads = []string{"4 " + reportPresent, "4 " + reportMatch}
	case "P79":
		want = append(want, "POST 201", "PUT 204", "GET 200")
		reads = []string{"4 " + reportAbsent, "5 " + reportAbsent, "7 " + reportMatch}
	case "P80":
		reads = []string{"4 " + reportAbsent}
	case "P81":
		want = append(want, "GET 200", "GET 200")
		reads = []string{"4 " + reportMatch, "5 " + reportMatch, "6 " + reportMatch}
	case "P84", "waitWrongID", "waitRecomputed", "waitMissing":
		want = []string{"POST 201", "POST 201", "POST 202", "POST 201", "PUT 204"}
		reads = []string{"3 " + waitAbsent, "4 " + reportAbsent}
		if c.name == "P84" {
			want = append(want, "GET 200", "GET 200")
			reads = append(reads, "5 "+waitMatch, "7 "+waitPresent)
		}
	}
	var got []string
	for _, call := range httpclient.History(ctx) {
		got = append(got, fmt.Sprintf("%s %d", call.Method, call.Status))
	}
	if !slices.Equal(got, want) || !slices.Equal(c.observations, reads) {
		return errors.New("unexpected HTTP or Redis observation sequence")
	}
	return nil
}

// The report counts all live payments on this server. Check the entire
// unfiltered list independently and remove only the IDs we just created.
func (c *reportCase) trackPayment(ctx context.Context, state *stepport.Scenario, name string) error {
	id := scenarioString(state, name)
	if uuid.Validate(id) != nil || slices.Contains(c.payments, id) {
		return errors.New("expected a fresh payment identity")
	}
	c.payments = append(c.payments, id)
	state.Cleanup(func(ctx context.Context) error {
		return paymentRequest(ctx, http.MethodDelete, "/"+id, http.StatusNoContent, nil)
	})
	var live []struct {
		ID, CustomerID, Status, Currency string
		Amount                           int
	}
	if err := paymentRequest(ctx, http.MethodGet, "", http.StatusOK, &live); err != nil || len(live) != len(c.payments) {
		return errors.New("unexpected number of live payments")
	}
	seen := make(map[string]bool)
	for _, p := range live {
		if !slices.Contains(c.payments, p.ID) || seen[p.ID] || p.CustomerID != scenarioString(state, "customerId") ||
			p.Status != "AUTHORIZED" || p.Currency != "BRL" || p.Amount != 1250 {
			return errors.New("unexpected payment in report input")
		}
		seen[p.ID] = true
	}
	if len(live) == 2 {
		before, err := redisTime(ctx, c.reader)
		c.before = before
		return err
	}
	return nil
}

func paymentRequest(ctx context.Context, method, suffix string, status int, target any) error {
	client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, method, os.Getenv("APP_URL")+"/payments"+suffix, nil)
	if err != nil {
		return errors.New("invalid payments endpoint")
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("PLAYGROUND_TOKEN"))
	trace := uuid.NewString()
	req.Header.Set("X-Correlation-ID", trace)
	res, err := client.Do(req)
	if err != nil {
		return errors.New("payment verification request failed")
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != status || res.Header.Get("X-Correlation-ID") != trace {
		return errors.New("invalid payment verification response")
	}
	if target != nil {
		decoder := json.NewDecoder(io.LimitReader(res.Body, 1<<20))
		if decoder.Decode(target) != nil || decoder.Decode(new(any)) != io.EOF {
			return errors.New("incomplete payment verification response")
		}
	}
	return nil
}

// Read through an independent connection with GET. The expected ID comes
// from the 202, and the count comes from the inputs, never a status read.
func (c *reportCase) verifyRecord(ctx context.Context, absent bool) error {
	key := c.record.Prefix + c.id
	if c.reader.Send("MULTI") != nil || c.reader.Send("GET", key) != nil ||
		c.reader.Send("PEXPIRETIME", key) != nil || c.reader.Send("TIME") != nil {
		return errors.New("cannot prepare independent report read")
	}
	reply, err := redigo.Values(redigo.DoContext(c.reader, ctx, "EXEC"))
	if err != nil || len(reply) != 3 {
		return errors.New("incomplete independent report read")
	}
	now, err := serverMillis(reply[2], nil)
	expiry, ok := reply[1].(int64)
	if err != nil || !ok {
		return errors.New("invalid independent report timing")
	}
	if now < c.before {
		return errors.New("reportResult: clockReversed")
	}
	if absent {
		if reply[0] != nil || expiry != -2 {
			return errors.New("unexpected report before release or after failure")
		}
		c.before = now
		return nil
	}
	raw, ok := reply[0].([]byte)
	var got struct {
		ID, Status string
		Count      int
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !ok || decoder.Decode(&got) != nil || decoder.Decode(&struct{}{}) != io.EOF ||
		got.ID != c.id || got.Status != "COMPLETED" || got.Count != 2 {
		return errors.New("independent report content check failed")
	}
	if expiry <= now || expiry < c.before+120000 || expiry > now+120000 || c.expiry != 0 && expiry != c.expiry {
		return errors.New("independent report expiry check failed")
	}
	c.expiry = expiry
	return nil
}

const controlJSON = `{"id":%q,"status":"COMPLETED","count":%d}`

func (c *reportCase) seedControl(ctx context.Context) error {
	if c.id == "" {
		return errors.New("missing control identity")
	}
	key := c.record.Prefix + c.id
	switch c.name {
	case "denied":
		_, err := redigo.DoContext(c.reader, ctx, "GET", key)
		var denial redigo.Error
		if !errors.As(err, &denial) || !strings.HasPrefix(string(denial), "NOPERM ") {
			return errors.New("expected a scoped reader denial")
		}
	case "wrongType":
		if n, err := redigo.Int(redigo.DoContext(c.fixture, ctx, "RPUSH", key, "item")); err != nil || n != 1 {
			return errors.New("cannot seed list control")
		}
	default:
		value := fmt.Sprintf(controlJSON, c.id, 2)
		if ok, err := redigo.String(redigo.DoContext(c.fixture, ctx, "SET", key, value, "NX", "PX", 120000)); err != nil || ok != "OK" {
			return errors.New("cannot seed report control")
		}
	}
	return nil
}

// Change just one property after a successful match, never a service key.
func (c *reportCase) changeControl(ctx context.Context) error {
	key := c.record.Prefix + c.id
	var value string
	switch c.name {
	case "wrongID":
		c.other = uuid.NewString()
		value = fmt.Sprintf(controlJSON, c.other, 2)
	case "wrongCount":
		value = fmt.Sprintf(controlJSON, c.id, 3)
	case "changedExpiry":
		if n, err := redigo.Int(redigo.DoContext(c.fixture, ctx, "PEXPIREAT", key, c.expiry+1)); err != nil || n != 1 {
			return errors.New("cannot renew report control")
		}
		return nil
	default:
		return nil
	}
	if ok, err := redigo.String(redigo.DoContext(c.fixture, ctx, "SET", key, value, "XX", "KEEPTTL")); err != nil || ok != "OK" {
		return errors.New("cannot substitute report control")
	}
	return nil
}
