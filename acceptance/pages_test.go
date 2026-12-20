//go:build acceptance

package acceptance_test

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
)

func TestPaymentPages(t *testing.T) {
	suite := externalSuite(t, "stepport.yaml")
	providers := []string{os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL")}
	for _, tc := range []struct {
		tag   string
		count int
	}{
		{"@P68", 0}, {"@P69", 1}, {"@P70", 3},
	} {
		t.Run(tc.tag, func(t *testing.T) {
			obs := observation{providers: providers, before: snapshot(t, providers...)}
			if status, report := runScenario(t, suite, tc.tag, &obs); status != 0 {
				t.Fatal(report)
			}
			if obs.customer == "" || len(obs.calls[0]) != tc.count || len(obs.calls[1]) != tc.count {
				t.Fatal("unexpected payment dependency call count")
			}
			for i, call := range obs.calls[1] {
				lookup := obs.calls[0][i].Request
				if call.Request.Method != "POST" || call.Request.URL != "/authorizations" || lookup.Method != "GET" || lookup.URL != "/customers/"+obs.customer {
					t.Fatal("unexpected payment dependency request")
				}
			}
			checkPageIDs(t, obs.customer, tc.count)
		})
	}
}

// Derive an independent expectation from the original unpaged endpoint.
// Read one item per request so every adjacent pair crosses a page boundary.
func checkPageIDs(t *testing.T, customer string, count int) {
	t.Helper()
	base, token := os.Getenv("APP_URL")+"/payments?", os.Getenv("PLAYGROUND_TOKEN")
	q := url.Values{"customerId": {customer}, "status": {"AUTHORIZED", "DECLINED"}}
	var all []payment
	if err := get(base+q.Encode(), token, http.StatusOK, &all); err != nil {
		t.Fatal(err)
	}
	if len(all) != count {
		t.Fatal("unexpected number of stored payments")
	}
	var want, got []string
	for _, item := range all {
		if item.ID == "" || item.CustomerID != customer {
			t.Fatal("invalid filtered payment")
		}
		want = append(want, item.ID)
	}
	slices.Sort(want)
	q.Set("limit", "1")
	for page := 0; page < max(count, 1); page++ {
		var result struct {
			Items      []payment
			NextCursor *string
		}
		if err := get(base+q.Encode(), token, http.StatusOK, &result); err != nil {
			t.Fatal(err)
		}
		if result.Items == nil || len(result.Items) != min(count, 1) || result.NextCursor == nil ||
			(*result.NextCursor == "") != (page+1 >= count) {
			t.Fatal("unexpected pagination boundary")
		}
		if count > 0 {
			got = append(got, result.Items[0].ID)
		}
		q.Set("cursor", *result.NextCursor)
	}
	if !slices.Equal(got, want) {
		t.Fatal("page sequence differs from original payment list")
	}
}

func TestPaymentReports(t *testing.T) {
	suite := externalSuite(t, "stepport.yaml")
	providers := []string{os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL")}
	for _, tag := range []string{"@P71", "@P72", "@P73"} {
		t.Run(tag, func(t *testing.T) {
			obs := observation{providers: providers, before: snapshot(t, providers...)}
			if status, report := runScenario(t, suite, tag, &obs); status != 0 {
				t.Fatal(report)
			}
			if len(obs.calls[0])+len(obs.calls[1]) != 0 {
				t.Fatal("report contacted a payment dependency")
			}
		})
	}
}

func TestHeldReportDeadline(t *testing.T) {
	suite := externalSuite(t, "stepport.yaml")
	providers := []string{os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL")}
	before := snapshot(t, providers...)
	const feature = `Feature: Hold an asynchronous payment report
Scenario: Time out without resubmission
    When I send an HTTP request to "POST /reports?mode=hold"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "reportId"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "250ms"
`
	var id string
	var report bytes.Buffer
	runner := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
				scenario, ok := stepport.FromContext(ctx)
				if !ok {
					return ctx, fmt.Errorf("missing report context")
				}
				value, _ := scenario.Get("reportId")
				id, _ = value.(string)
				history := httpclient.History(ctx)
				if len(history) != 1 || history[0].Method != "POST" || history[0].Status != http.StatusAccepted {
					t.Error("original submission not preserved on timeout")
				}
				return ctx, nil
			})
			suite.Register(sc)
		},
		Options: &godog.Options{
			FeatureContents: []godog.Feature{{Name: "held.feature", Contents: []byte(feature)}},
			DefaultContext:  t.Context(), Strict: true, Concurrency: 1, Format: "progress", NoColors: true, Output: &report,
		},
	}
	status := runner.Run()
	checkReport(t, report.String())
	if id == "" || status == 0 || !strings.Contains(report.String(), "condition not met within 250ms") {
		t.Fatalf("expected a held report deadline: %s", report.String())
	}
	base, token := os.Getenv("APP_URL")+"/reports/"+url.PathEscape(id), os.Getenv("PLAYGROUND_TOKEN")
	var result struct{ ID, Status string }
	if err := get(base, token, http.StatusOK, &result); err != nil || result.ID != id || result.Status != "PENDING" {
		t.Fatal("polling changed a held report")
	}
	if err := exchange(http.MethodPut, base, token, nil, http.StatusNoContent, nil); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(before, snapshot(t, providers...)) {
		t.Fatal("polling triggered payment calls")
	}
}
