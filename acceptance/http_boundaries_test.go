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
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/google/uuid"
	"github.com/stepport/stepport-go"
)

const paymentLimit = 64 << 10

// Change only one payload at a time. Trailing whitespace keeps even the
// first 64 KiB valid, so silently clipping an oversized body fails the test.
func TestHTTPBodyLimits(t *testing.T) {
	suite := externalSuite(t, "stepport.yaml")
	providers := []string{os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL")}
	for _, size := range []int{paymentLimit - 1, paymentLimit, paymentLimit + 1} {
		for _, target := range []string{"payment", "bank", "xml"} {
			t.Run(fmt.Sprintf("%s/%d", target, size), func(t *testing.T) {
				before := snapshot(t, providers...)
				t.Cleanup(func() {
					if !maps.Equal(before, snapshot(t, providers...)) {
						t.Error("unexpected traffic or missing WireMock cleanup")
					}
				})
				if target == "xml" {
					checkChunkedXML(t, size)
					return
				}
				observed := observation{providers: providers, before: before}
				checkPaymentLimit(t, suite, &observed, target, size)
			})
		}
	}
}

func paddedPayload(t *testing.T, document string, size int) string {
	t.Helper()
	if size < paymentLimit-1 || size > paymentLimit+1 || len(document) > size {
		t.Fatal("invalid boundary fixture size")
	}
	return document + strings.Repeat(" ", size-len(document))
}

// Inspect the actual bytes received on loopback before forwarding to the
// pinned service. An unknown length must stay unknown on the second hop.
func boundaryReceiver(t *testing.T, path, payload string, size int, chunked bool) string {
	t.Helper()
	app, err := url.Parse(os.Getenv("APP_URL"))
	if err != nil || app.Host == "" {
		t.Fatal("expected the Playground base URL")
	}
	length := int64(size)
	if chunked {
		length = -1
	}
	proxy := httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(app)
		p.Out.Header.Set("Authorization", "Bearer "+os.Getenv("PLAYGROUND_TOKEN"))
		p.Out.Header.Set("X-Correlation-ID", "boundary-check")
	}}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(io.LimitReader(r.Body, paymentLimit+2))
		if calls.Add(1) != 1 || r.Method != http.MethodPost || r.URL.RequestURI() != path ||
			err != nil || r.ContentLength != length || len(data) != size || string(data) != payload {
			t.Errorf("unexpected request, got %d bytes with length %d", len(data), r.ContentLength)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(data))
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		server.Close()
		if calls.Load() != 1 {
			t.Errorf("expected one request, got %d", calls.Load())
		}
	})
	return server.URL + path
}

func checkPaymentLimit(t *testing.T, suite *stepport.Suite, observed *observation, target string, size int) {
	t.Helper()
	customer := uuid.NewString()
	input := fmt.Sprintf(`{"customerId":%q,"amount":1250,"currency":"BRL"}`, customer)
	reply := `{"decision":"AUTHORIZED"}`
	inputSize, replySize := len(input), len(reply)
	status := http.StatusCreated
	result := `And the HTTP response field "$.status" should equal "AUTHORIZED"
    And I save the HTTP response field "$.id" as "paymentId"`
	if target == "payment" {
		inputSize = size
		input = paddedPayload(t, input, size)
		if size > paymentLimit {
			status = http.StatusBadRequest
			result = `And the HTTP response field "$.code" should equal "INVALID_REQUEST"
    And the HTTP provider "customer" should have received no requests
    And the HTTP provider "bank" should have received no requests`
		}
	} else {
		replySize = size
		reply = paddedPayload(t, reply, size)
		if size > paymentLimit {
			status = http.StatusBadGateway
			result = `And the HTTP response field "$.code" should equal "INVALID_BANK_RESPONSE"`
		}
	}
	if !json.Valid([]byte(input)) || !json.Valid([]byte(reply)) {
		t.Fatal("invalid boundary fixture")
	}
	address := boundaryReceiver(t, "/payments", input, inputSize, false)
	// Keep the byte-exact bodies out of the Gherkin parser and JSON encoder.
	feature := fmt.Sprintf(`Feature: Enforce payment limits
  Scenario: Check the payment and the bank decision independently
    Given I start observing HTTP provider "customer"
    And I start observing HTTP provider "bank"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "broken-bank" is enabled with response
      """json
      {"status":200,"headers":{"Content-Type":"application/json"},"bodyText":"${reply}"}
      """
    And I set the HTTP request headers
      | name         | value            |
      | Content-Type | application/json |
    When I send an HTTP request to "POST ${receiver}" with body
      """text
      ${input}
      """
    Then the HTTP response status should be %d
    %s
`, status, result)
	var report bytes.Buffer
	runner := godog.TestSuite{
		Options: &godog.Options{
			FeatureContents: []godog.Feature{{Name: "limits.feature", Contents: []byte(feature)}},
			Strict:          true, Concurrency: 1, DefaultContext: t.Context(), Format: "progress", NoColors: true, Output: &report,
		},
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			sc.After(observed.record)
			suite.Register(sc)
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				state, _ := stepport.FromContext(ctx)
				for key, value := range map[string]string{"customerId": customer, "input": input, "reply": reply, "receiver": address} {
					if err := state.Set(key, value); err != nil {
						return ctx, err
					}
				}
				return ctx, nil
			})
		},
	}
	code := runner.Run()
	checkReport(t, report.String())
	if code != 0 || observed.runs != 1 {
		t.Fatalf("expected one successful boundary scenario: %s", report.String())
	}
	if status == http.StatusBadRequest {
		if len(observed.calls[0])+len(observed.calls[1]) != 0 {
			t.Error("oversized payment triggered dependency traffic")
		}
	} else {
		observed.checkCalls(t, t.Name())
		recorded := observed.calls[1][0].Response
		if recorded.Status != http.StatusOK || len(recorded.Body) != replySize || recorded.Body != reply {
			t.Errorf("expected a recorded 200 and %d exact bank bytes, got %d bytes", replySize, len(recorded.Body))
		}
	}
	if status == http.StatusCreated {
		checkStoredPayment(t, t.Name(), observed.payment, customer)
		return
	}
	var saved []payment
	if err := get(os.Getenv("APP_URL")+"/payments?customerId="+customer, os.Getenv("PLAYGROUND_TOKEN"), http.StatusOK, &saved); err != nil {
		t.Fatal(err)
	}
	if saved == nil || len(saved) != 0 {
		t.Error("expected no stored payment after rejection")
	}
}

func checkChunkedXML(t *testing.T, size int) {
	t.Helper()
	input := paddedPayload(t, "<receipt>café</receipt>", size)
	address := boundaryReceiver(t, "/test/xml", input, size, true)
	// Hide the reader size from net/http to force chunked HTTP/1.1.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, address, io.NopCloser(strings.NewReader(input)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/xml")
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, paymentLimit+2))
	if err != nil {
		t.Fatal(err)
	}
	if size <= paymentLimit {
		if res.StatusCode != http.StatusOK || string(body) != input {
			t.Errorf("expected %d unchanged XML bytes, got status %d and %d bytes", size, res.StatusCode, len(body))
		}
		return
	}
	var failure struct{ Code string }
	if res.StatusCode != http.StatusBadRequest || json.Unmarshal(body, &failure) != nil || failure.Code != "INVALID_REQUEST" {
		t.Error("expected a 400 INVALID_REQUEST for oversized XML")
	}
}
