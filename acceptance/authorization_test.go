//go:build acceptance

package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

// The oracle uses only the public Playground and WireMock APIs. It never
// registers steps or uses the framework's comparison or provider code.
func TestAuthorization(t *testing.T) {
	suite := paymentSuite()
	if err := suite.Validate(); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tag := range []string{
		"@P01", "@P01", "@P02", "@P08", "@P09",
		"@P16", "@P17", "@P18", "@P19", "@P20",
		"@P21", "@P22", "@P23", "@P24", "@P26", "@P28",
	} {
		t.Run(tag, func(t *testing.T) {
			customer, bank := os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL")
			before := snapshot(t, customer, bank)
			var report bytes.Buffer
			observed := observation{providers: [2]string{customer, bank}, before: before}
			runner := godog.TestSuite{
				Name: "payments",
				ScenarioInitializer: func(sc *godog.ScenarioContext) {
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
			if !maps.Equal(before, snapshot(t, customer, bank)) {
				t.Error("cleanup changed the original WireMock mappings or journal")
			}
			if observed.runs != 1 {
				t.Fatalf("expected one scenario, got %d", observed.runs)
			}
			if tag == "@P26" {
				const diagnostic = "httpclient.body: $.amount: expected 1251, got 1250"
				if status == 0 || !strings.Contains(report.String(), diagnostic) || strings.Contains(report.String(), "cleanup:") {
					t.Fatalf("expected only the amount mismatch, got %s", &report)
				}
			} else if status != 0 {
				t.Fatal(&report)
			}
			calls := observed.calls
			switch tag {
			case "@P21", "@P22", "@P23", "@P24", "@P28":
				if len(calls[0])+len(calls[1]) != 0 || observed.customer != "" || observed.payment != "" {
					t.Error("transport scenario made a dependency call or inherited payment state")
				}
				return
			}
			if observed.customer == "" || seen[observed.customer] {
				t.Fatal("missing or reused customerId")
			}
			seen[observed.customer] = true
			if len(calls[0]) != 1 || len(calls[1]) != 1 {
				t.Fatalf("customer calls = %d, bank calls = %d", len(calls[0]), len(calls[1]))
			}
			checkCalls(t, observed.customer, calls[0][0], calls[1][0])
			if tag != "@P26" {
				if observed.payment == "" || seen[observed.payment] {
					t.Fatal("missing or reused paymentId")
				}
				seen[observed.payment] = true
				checkStoredPayment(t, tag, observed.payment, observed.customer)
			}
		})
	}
}

type payment struct {
	ID, CustomerID, Status, Description, Currency string
	Amount                                        int64
}

func checkStoredPayment(t *testing.T, tag, id, customer string) {
	t.Helper()
	base, token := os.Getenv("APP_URL")+"/payments", os.Getenv("PLAYGROUND_TOKEN")
	endpoint := base + "/" + url.PathEscape(id)
	if tag == "@P20" {
		var failure struct{ Code string }
		if err := get(endpoint, token, http.StatusNotFound, &failure); err != nil {
			t.Fatal(err)
		}
		if failure.Code != "PAYMENT_NOT_FOUND" {
			t.Error("expected the deleted payment to be absent")
		}
		return
	}
	want := payment{ID: id, CustomerID: customer, Status: "AUTHORIZED", Amount: 1250, Currency: "BRL"}
	switch tag {
	case "@P02":
		want.Status = "DECLINED"
	case "@P18":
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
	if tag == "@P08" || tag == "@P09" || tag == "@P17" {
		// Replay or conflict must not create a second record for the customer.
		var entries []payment
		if err := get(base+"?customerId="+url.QueryEscape(customer), token, http.StatusOK, &entries); err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 || entries[0] != want {
			t.Error("expected exactly the original payment for this customer")
		}
	}
}

type observation struct {
	providers         [2]string
	before            map[string]bool
	runs              int
	customer, payment string
	calls             [2][]request
}

func (o *observation) record(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
	o.runs++
	state, ok := stepport.FromContext(ctx)
	if !ok {
		return ctx, fmt.Errorf("missing scenario state")
	}
	customer, _ := state.Get("customerId")
	payment, _ := state.Get("paymentId")
	o.customer, _ = customer.(string)
	o.payment, _ = payment.(string)
	for i, base := range o.providers {
		var journal struct{ Requests []event }
		endpoint := base + "/__admin/requests"
		if err := get(endpoint, "", http.StatusOK, &journal); err != nil {
			return ctx, err
		}
		for _, e := range journal.Requests {
			if !o.before[endpoint+"/"+e.ID] {
				o.calls[i] = append(o.calls[i], e.Request)
			}
		}
	}
	return ctx, nil
}

type event struct {
	ID      string
	Request request
}

type request struct {
	Method, URL, Body string
	Headers           map[string]json.RawMessage
}

func checkCalls(t *testing.T, id string, customer, bank request) {
	t.Helper()
	if customer.Method != "GET" || customer.URL != "/customers/"+id || bank.Method != "POST" || bank.URL != "/authorizations" {
		t.Error("unexpected integration method or path")
	}
	var body struct {
		CustomerID, Currency string
		Amount               int64
	}
	if err := json.Unmarshal([]byte(bank.Body), &body); err != nil || body.CustomerID != id || body.Amount != 1250 || body.Currency != "BRL" {
		t.Error("bank did not receive the expected customer, amount and currency")
	}
	header := func(r request, key string) string {
		for name, value := range r.Headers {
			if strings.EqualFold(name, key) {
				return string(value)
			}
		}
		return ""
	}
	trace := header(customer, "X-Correlation-ID")
	if trace == "" || trace == `""` || trace != header(bank, "X-Correlation-ID") {
		t.Error("missing or inconsistent correlation ID")
	}
	if header(customer, "Authorization") != "" || header(bank, "Authorization") != "" {
		t.Error("Playground forwarded credentials")
	}
}

// Compare IDs, not just counts, so replacing an unrelated resource fails too.
func snapshot(t *testing.T, providers ...string) map[string]bool {
	t.Helper()
	ids := map[string]bool{}
	for _, base := range providers {
		for _, kind := range []string{"mappings", "requests"} {
			endpoint := base + "/__admin/" + kind
			var result map[string]json.RawMessage
			if err := get(endpoint, "", http.StatusOK, &result); err != nil {
				t.Fatal(err)
			}
			var entries []struct{ ID string }
			if err := json.Unmarshal(result[kind], &entries); err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				ids[endpoint+"/"+entry.ID] = true
			}
		}
	}
	return ids
}

func get(endpoint, token string, wantStatus int, out any) error {
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Correlation-ID", "independent-check")
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != wantStatus {
		return fmt.Errorf("independent GET %s: expected status %d, got %d", req.URL.Path, wantStatus, res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
}
