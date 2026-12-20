//go:build acceptance

package acceptance_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

// The oracle uses only the public Playground and WireMock APIs. It never
// registers steps or uses the framework's comparison or provider code.
func TestAuthorization(t *testing.T) {
	suite := externalSuite(t, "stepport.yaml")
	customer, bank := os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL")
	seedProbe(t, customer)
	seedProbe(t, bank)
	before := snapshot(t, customer, bank)
	seen := map[string]bool{}
	for _, tag := range []string{
		"@P01", "@P01", "@P02", "@P03", "@P04", "@P05", "@P06", "@P07",
		"@P08", "@P09", "@P10", "@P11", "@P12", "@P13",
		"@P16", "@P17", "@P18", "@P19", "@P20",
		"@P21", "@P22", "@P23", "@P24", "@P26", "@P28", "@P32",
		"@P33", "@P34", "@P35", "@P36", "@P37", "@P38", "@P40", "@P41",
		"@P44", "@P45", "@P46", "@P47", "@P48", "@P60",
		"@P63", "@P64", "@P65", "@P66", "@P67",
	} {
		t.Run(tag, func(t *testing.T) {
			observed := observation{providers: []string{customer, bank}, before: before}
			status, report := runScenario(t, suite, tag, &observed)
			if tag == "@P26" {
				expectedDiagnostic(t, tag).check(t, status, report)
			} else if status != 0 {
				t.Fatal(report)
			}
			calls := observed.calls
			switch tag {
			case "@P21", "@P22", "@P23", "@P24", "@P28", "@P33", "@P34", "@P35", "@P44", "@P45", "@P46", "@P47", "@P48":
				if len(calls[0])+len(calls[1]) != 0 || observed.customer != "" || observed.payment != "" {
					t.Error("transport scenario made a dependency call or inherited payment state")
				}
				return
			}
			if observed.customer == "" || seen[observed.customer] {
				t.Fatal("missing or reused customerId")
			}
			seen[observed.customer] = true
			observed.checkCalls(t, tag)
			id := checkStoredPayment(t, tag, observed.payment, observed.customer)
			if id != "" {
				if seen[id] {
					t.Fatal("reused paymentId")
				}
				seen[id] = true
			}
		})
	}
}

func runScenario(t *testing.T, suite *stepport.Suite, tag string, observed *observation) (int, string) {
	t.Helper()
	var report bytes.Buffer
	runner := godog.TestSuite{
		Name: "payments",
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			sc.StepContext().Before(func(ctx context.Context, _ *godog.Step) (context.Context, error) {
				observed.stepStarted = time.Now()
				return ctx, nil
			})
			sc.StepContext().After(func(ctx context.Context, step *godog.Step, _ godog.StepResultStatus, _ error) (context.Context, error) {
				if step.Text == `I send an HTTP request to "create-payment" using "requests/payment.json"` {
					observed.createDuration = time.Since(observed.stepStarted)
				}
				return ctx, nil
			})
			// Observe the actual requests just before StepPort's cleanup hook.
			sc.After(observed.record)
			suite.Register(sc)
		},
		Options: &godog.Options{
			Paths: []string{"features"}, Tags: tag, Strict: true, Concurrency: 1,
			Format: "progress", NoColors: true, Output: &report, DefaultContext: t.Context(),
		},
	}
	status := runner.Run()
	checkReport(t, report.String())
	if !maps.Equal(observed.before, snapshot(t, observed.providers...)) {
		t.Error("cleanup changed the original WireMock mappings, scenarios or journal")
	}
	if observed.runs != 1 {
		t.Fatalf("expected one scenario, got %d", observed.runs)
	}
	return status, report.String()
}

type payment struct {
	ID, CustomerID, Status, Description, Currency string
	Amount                                        int64
}

func checkStoredPayment(t *testing.T, tag, id, customer string) string {
	t.Helper()
	base, token := os.Getenv("APP_URL")+"/payments", os.Getenv("PLAYGROUND_TOKEN")
	var entries []payment
	if err := get(base+"?customerId="+url.QueryEscape(customer), token, http.StatusOK, &entries); err != nil {
		t.Fatal(err)
	}
	if entries == nil {
		t.Fatal("expected a payment list")
	}
	switch tag {
	case "@P03", "@P05", "@P06", "@P07", "@P11", "@P12", "@P13", "@P32", "@P39", "@P40", "@P41", "@P42":
		if len(entries) != 0 || id != "" {
			t.Error("failed creation left a payment behind")
		}
		return ""
	case "@P04", "@P10", "@P15", "@P26":
		// These scenarios do not save the ID, even though creation succeeded.
		if len(entries) != 1 {
			t.Fatal("expected one payment")
		}
		id = entries[0].ID
	}
	if id == "" {
		t.Fatal("missing paymentId")
	}
	endpoint := base + "/" + url.PathEscape(id)
	if tag == "@P20" || tag == "@P36" {
		var failure struct{ Code string }
		if err := get(endpoint, token, http.StatusNotFound, &failure); err != nil {
			t.Fatal(err)
		}
		if failure.Code != "PAYMENT_NOT_FOUND" || len(entries) != 0 {
			t.Error("expected the deleted payment to be absent")
		}
		return id
	}
	want := payment{ID: id, CustomerID: customer, Status: "AUTHORIZED", Amount: 1250, Currency: "BRL"}
	switch tag {
	case "@P02", "@P15", "@P38":
		want.Status = "DECLINED"
	case "@P18", "@P63", "@P64":
		want.Description = "Order 714"
	case "@P19":
		want.Status = "REFUNDED"
	}
	var saved payment
	if err := get(endpoint, token, http.StatusOK, &saved); err != nil {
		t.Fatal(err)
	}
	if saved != want {
		t.Errorf("stored payment does not match the expected %s record", want.Status)
	}
	if len(entries) != 1 || entries[0] != want {
		t.Error("expected exactly one matching payment for this customer")
	}
	return id
}

type observation struct {
	stepStarted              time.Time
	createDuration           time.Duration
	finalStepDuration        time.Duration
	providers                []string
	before                   map[string]bool
	runs                     int
	customer, payment, trace string
	capturedAmount           json.Number
	selectedAmount           json.Number
	capturedChannel          string
	calls                    [][]event
}

func (o *observation) record(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
	o.finalStepDuration = time.Since(o.stepStarted)
	o.runs++
	state, ok := stepport.FromContext(ctx)
	if !ok {
		return ctx, fmt.Errorf("missing scenario state")
	}
	customer, _ := state.Get("customerId")
	payment, _ := state.Get("paymentId")
	o.customer, _ = customer.(string)
	o.payment, _ = payment.(string)
	trace, _ := state.Get("traceId")
	o.trace, _ = trace.(string)
	amount, _ := state.Get("capturedAmount")
	o.capturedAmount, _ = amount.(json.Number)
	selected, _ := state.Get("selectedAmount")
	o.selectedAmount, _ = selected.(json.Number)
	channel, _ := state.Get("capturedChannel")
	o.capturedChannel, _ = channel.(string)
	o.calls = make([][]event, len(o.providers))
	for i, base := range o.providers {
		var journal struct{ Requests []event }
		endpoint := base + "/__admin/requests"
		if err := get(endpoint, "", http.StatusOK, &journal); err != nil {
			return ctx, err
		}
		for _, e := range journal.Requests {
			if !o.before[endpoint+"/"+e.ID] {
				o.calls[i] = append(o.calls[i], e)
			}
		}
	}
	return ctx, nil
}

type event struct {
	ID                 string
	Request            request
	ResponseDefinition struct {
		Status                 int
		FixedDelayMilliseconds int
		ChunkedDribbleDelay    struct{ NumberOfChunks, TotalDuration int }
	}
	StubMapping struct{ ID string }
	Timing      struct{ TotalTime *int64 }
	Response    struct {
		Status      int
		Body, Fault string
		Headers     map[string]json.RawMessage
	}
}

type request struct {
	Method, URL, Body, BodyAsBase64 string
	LoggedDate                      *int64
	Headers                         map[string]json.RawMessage
}

func (r request) header(name string) string {
	var value string
	for key, raw := range r.Headers {
		if strings.EqualFold(key, name) && (value != "" || json.Unmarshal(raw, &value) != nil) {
			return ""
		}
	}
	return value
}

func (r request) checkTrace(t *testing.T, want string) string {
	t.Helper()
	for key := range r.Headers {
		if strings.EqualFold(key, "Authorization") || strings.EqualFold(key, "Idempotency-Key") {
			t.Error("Playground forwarded credentials or an idempotency key")
		}
	}
	trace := r.header("X-Correlation-ID")
	if trace == "" || want != "" && trace != want {
		t.Error("missing or inconsistent correlation ID")
	}
	return trace
}

func (o observation) checkCalls(t *testing.T, tag string) {
	t.Helper()
	customers, banks := o.calls[0], o.calls[1]
	wantCustomer, wantBank := []int{200}, 1
	switch tag {
	case "@P03":
		wantCustomer, wantBank = []int{404}, 0
	case "@P05", "@P06", "@P07":
		wantCustomer, wantBank = nil, 0
	case "@P10":
		wantCustomer = []int{503, 200}
	case "@P37":
		wantCustomer = []int{503, 503, 200}
	case "@P11":
		wantCustomer, wantBank = []int{503, 503}, 0
	}
	if len(customers) != len(wantCustomer) || len(banks) != wantBank {
		t.Fatalf("customer calls = %d, bank calls = %d, expected %d and %d", len(customers), len(banks), len(wantCustomer), wantBank)
	}
	switch tag {
	case "@P10":
		// Read the reverse journal directly. Compare the two arrival times
		// on one server and time the enclosing send with a separate clock.
		first, next := customers[1], customers[0]
		if first.Request.LoggedDate == nil || next.Request.LoggedDate == nil || first.Timing.TotalTime == nil {
			t.Fatal("missing customer timing evidence")
		}
		spacing := *next.Request.LoggedDate - *first.Request.LoggedDate
		service := *first.Timing.TotalTime
		if spacing < 50 || spacing > 2000 || service < 50 || service > 2000 || o.createDuration < 50*time.Millisecond {
			t.Errorf("customer starts %dms apart, first reply %dms, payment step %s", spacing, service, o.createDuration)
		}
	case "@P12", "@P42":
		// Include step overhead in the independent measurement. The 504
		// must follow the 500ms bank deadline and precede its 2s reply.
		if o.createDuration < 450*time.Millisecond || o.createDuration > 1750*time.Millisecond {
			t.Errorf("unexpected timeout step duration %s", o.createDuration)
		}
	case "@P20":
		if n := len(banks[0].Request.Body); n != 84 {
			t.Errorf("expected 84 bytes in the bank payload, got %d", n)
		}
	}
	trace := o.trace
	if (tag == "@P04" || tag == "@P10" || tag == "@P11") && trace == "" {
		t.Error("missing explicit traceId")
	}
	for i, status := range wantCustomer {
		// This pinned WireMock returns the latest event first for these
		// sequential GETs. Verify both the actual reply and the mapping.
		call := customers[len(customers)-1-i]
		customer := call.Request
		if customer.Method != "GET" || customer.URL != "/customers/"+o.customer || call.ResponseDefinition.Status != status ||
			call.Response.Status != status || call.Response.Fault != "" {
			t.Errorf("unexpected customer request or status for attempt %d", i+1)
		}
		if tag == "@P10" && i == 1 {
			var result struct{ ID string }
			headers := request{Headers: call.Response.Headers}
			if headers.header("Content-Type") != "application/json" || json.Unmarshal([]byte(call.Response.Body), &result) != nil || result.ID != o.customer {
				t.Error("recovery reply did not identify the requested customer")
			}
		}
		trace = customer.checkTrace(t, trace)
	}
	if wantBank == 0 {
		return
	}
	bank := banks[0].Request
	switch tag {
	case "@P32", "@P40":
		want := "EMPTY_RESPONSE"
		if tag == "@P40" {
			want = "CONNECTION_RESET_BY_PEER"
		}
		if banks[0].Response.Fault != want {
			t.Error("bank did not record the expected connection fault")
		}
	case "@P41":
		response := banks[0].Response
		headers := request{Headers: response.Headers}
		if response.Status != 429 || headers.header("Retry-After") != "1" {
			t.Error("bank did not return the expected throttle response")
		}
	case "@P39":
		if banks[0].ResponseDefinition.FixedDelayMilliseconds != 2000 {
			t.Error("missing bank delay for keyed timeout")
		}
	case "@P42":
		delay := banks[0].ResponseDefinition.ChunkedDribbleDelay
		if delay.NumberOfChunks != 6 || delay.TotalDuration != 1200 {
			t.Error("expected a bank response delivered over 1200ms in six parts")
		}
	}
	if bank.Method != "POST" || bank.URL != "/authorizations" {
		t.Error("unexpected bank method or path")
	}
	var body struct {
		CustomerID, Currency string
		Amount               int64
	}
	if err := json.Unmarshal([]byte(bank.Body), &body); err != nil || body.CustomerID != o.customer || body.Amount != 1250 || body.Currency != "BRL" {
		t.Error("bank did not receive the expected customer, amount and currency")
	}
	bank.checkTrace(t, trace)
}

// Compare IDs, not just counts, so replacing an unrelated resource fails too.
func snapshot(t *testing.T, providers ...string) map[string]bool {
	t.Helper()
	ids := map[string]bool{}
	for _, base := range providers {
		for _, kind := range []string{"mappings", "requests", "scenarios"} {
			endpoint := base + "/__admin/" + kind
			var result map[string]json.RawMessage
			if err := get(endpoint, "", http.StatusOK, &result); err != nil {
				t.Fatal(err)
			}
			var entries []struct{ ID, State string }
			if err := json.Unmarshal(result[kind], &entries); err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				key := endpoint + "/" + entry.ID
				if kind == "scenarios" {
					key += "/" + entry.State
				}
				ids[key] = true
			}
		}
	}
	return ids
}

func get(endpoint, token string, wantStatus int, out any) error {
	return exchange(http.MethodGet, endpoint, token, nil, wantStatus, out)
}

func exchange(method, endpoint, token string, body io.Reader, wantStatus int, out any) error {
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Correlation-ID", "independent-check")
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != wantStatus {
		return fmt.Errorf("independent %s %s: expected status %d, got %d", method, req.URL.Path, wantStatus, res.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
}

// A separate owner advances a stateful mapping on each instance. The mapping,
// its current state and the event must survive even the intentional failure.
func seedProbe(t *testing.T, base string) {
	t.Helper()
	name := rand.Text()
	path := "/stepport-probe/" + name
	admin := base + "/__admin/"
	mapping := fmt.Sprintf(`{
		"scenarioName": %q, "requiredScenarioState": "Started", "newScenarioState": "Observed",
		"request": {"method":"GET","urlPath":%q}, "response": {"status":204}
	}`, name, path)
	var stub struct{ ID string }
	if err := exchange(http.MethodPost, admin+"mappings", "", strings.NewReader(mapping), http.StatusCreated, &stub); err != nil {
		t.Fatal(err)
	}
	own := func(kind, id string) {
		t.Helper()
		if ok, _ := regexp.MatchString(`^[[:xdigit:]]{8}(-[[:xdigit:]]{4}){3}-[[:xdigit:]]{12}$`, id); !ok {
			t.Fatal("invalid WireMock probe ID")
		}
		t.Cleanup(func() {
			if err := exchange(http.MethodDelete, admin+kind+"/"+id, "", nil, http.StatusOK, nil); err != nil {
				t.Error(err)
			}
		})
	}
	own("mappings", stub.ID)
	if err := get(base+path, "", http.StatusNoContent, nil); err != nil {
		t.Fatal(err)
	}
	var journal struct{ Requests []event }
	if err := get(admin+"requests?matchingStub="+stub.ID, "", http.StatusOK, &journal); err != nil {
		t.Fatal(err)
	}
	if len(journal.Requests) != 1 || journal.Requests[0].StubMapping.ID != stub.ID || journal.Requests[0].Request.URL != path {
		t.Fatal("missing or unrelated WireMock probe event")
	}
	own("requests", journal.Requests[0].ID)
}
