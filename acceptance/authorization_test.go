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
	for _, tag := range []string{"@P01", "@P01", "@P02", "@P26"} {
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
			if observed.customer == "" || seen[observed.customer] {
				t.Fatal("missing or reused customerId")
			}
			seen[observed.customer] = true
			calls := observed.calls
			if len(calls[0]) != 1 || len(calls[1]) != 1 {
				t.Fatalf("customer calls = %d, bank calls = %d", len(calls[0]), len(calls[1]))
			}
			checkCalls(t, observed.customer, calls[0][0], calls[1][0])
			if tag == "@P01" || tag == "@P02" {
				if observed.payment == "" || seen[observed.payment] {
					t.Fatal("missing or reused paymentId")
				}
				seen[observed.payment] = true
				var saved struct{ ID, CustomerID, Status string }
				endpoint := os.Getenv("APP_URL") + "/payments/" + url.PathEscape(observed.payment)
				if err := get(endpoint, os.Getenv("PLAYGROUND_TOKEN"), &saved); err != nil {
					t.Fatal(err)
				}
				wantStatus := "AUTHORIZED"
				if tag == "@P02" {
					wantStatus = "DECLINED"
				}
				if saved.ID != observed.payment || saved.CustomerID != observed.customer || saved.Status != wantStatus {
					t.Errorf("saved ID did not select the expected %s payment", wantStatus)
				}
			}
		})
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
		if err := get(endpoint, "", &journal); err != nil {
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
			if err := get(endpoint, "", &result); err != nil {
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

func get(endpoint, token string, out any) error {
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
	if res.StatusCode != 200 {
		return fmt.Errorf("independent GET %s: status %d", req.URL.Path, res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
}
