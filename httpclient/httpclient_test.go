package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

func TestConfiguration(t *testing.T) {
	for _, tc := range []struct{ base, method, path string }{
		{"", "POST", "/items"},
		{"file:///tmp", "POST", "/items"},
		{"http://user:secret@example.test", "POST", "/items"},
		{"http://example.test", "NOT VALID", "/items"},
		{"http://example.test", "POST", "//other.test/items"},
		{"http://example.test", "POST", "https://other.test/items"},
	} {
		cfg := config{Timeout: 1, BaseURL: tc.base, Endpoints: map[string]endpoint{"list": {Method: tc.method, Path: tc.path}}}
		if err := cfg.validate(); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("invalid or unsafe result for %q %q: %v", tc.method, tc.path, err)
		}
	}
	if err := (config{}).validate(); err == nil {
		t.Error("zero timeout accepted")
	}
	if err := (config{Timeout: 1, Headers: map[string]string{"X-ID": "a", "x-id": "b"}}).validate(); err == nil {
		t.Error("duplicate header accepted")
	}
}

func TestTransportErrors(t *testing.T) {
	for _, cause := range []error{context.DeadlineExceeded, context.Canceled, io.EOF} {
		err := transportError("test", "send request", fmt.Errorf("sensitive marker: %w", cause))
		if strings.Contains(err.Error(), "sensitive marker") || (cause != io.EOF && !errors.Is(err, cause)) {
			t.Errorf("unexpected diagnostic for %v", cause)
		}
	}
}

func writeResponse(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := io.WriteString(w, body); err != nil {
		t.Errorf("write test response: %v", err)
	}
}

func TestRequests(t *testing.T) {
	const secret = "sensitive-test-marker"
	const reply = `{"id":9007199254740993,"note":null}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" ||
			r.Header.Get("Authorization") != "Bearer "+secret {
			t.Error("wrong method or headers")
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != `{"id":"`+r.Header.Get("X-ID")+`"}` || r.Header.Get("X-ID") == "" {
			t.Error("fixture and header should share a generated ID")
		}
		switch r.URL.Path {
		case "/api/items":
			w.WriteHeader(201)
			writeResponse(t, w, reply)
		case "/api/list":
			writeResponse(t, w, `{"items":[`+reply+`,{"id":9007199254740992}],"status":"DECLINED","marker":"#{ignore}","token":73718246}`)
		case "/api/receipt":
			w.Header().Set("Content-Type", "application/xml")
			writeResponse(t, w, `<receipt code="OK"><line>A &amp; B</line><line>ABC</line></receipt>`)
		case "/api/redirect":
			http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
		case "/api/large":
			writeResponse(t, w, strings.Repeat("a", maxResponseBytes+1))
		case "/api/denied":
			w.WriteHeader(401)
			writeResponse(t, w, "private-body")
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	t.Setenv("HTTP_TEST_TOKEN", secret)
	for name, data := range map[string]string{
		"item.json":    `{"id":"${id}"}`,
		"reply.json":   reply,
		"partial.yaml": "items: [{id: 9007199254740992}, {id: 9007199254740993}]",
		"pattern.json": `{"items":"#{array}","status":"#{regex:^[A-Z]+$}","marker":"#{string}","token":"#{number}"}`,
		"literal.json": `{"items":"#{ignore}","status":"${marker}","marker":"#{string}","token":"#{number}"}`,
		"stepport.yaml": fmt.Sprintf(`fixtures: %q
assertions:
  fixtures:
    partial.yaml:
      allowExtraFields: true
      unorderedArrays: true
httpclient:
  timeout: 5s
  baseURL: %s/api/
  headers:
    X-ID: "${id}"
    Authorization: "Bearer ${env.HTTP_TEST_TOKEN}"
  endpoints:
    create: {method: POST, path: /items}
    list: {method: POST, path: /list}
    receipt: {method: POST, path: /receipt}
    redirect: {method: POST, path: /redirect}
    large: {method: POST, path: /large}
    denied: {method: POST, path: /denied}
`, dir, server.URL),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	suite := stepport.New(stepport.WithConfig(filepath.Join(dir, "stepport.yaml")))
	suite.Use(New())
	if err := suite.Validate(); err != nil {
		t.Fatal(err)
	}

	const send = `When I send an HTTP request to "create" using "item.json"
`
	const list = `When I send an HTTP request to "list" using "item.json"
`
	const receipt = `When I send an HTTP request to "receipt" using "item.json"
`
	for _, tc := range []struct{ name, steps, wantError string }{
		{"success", send + `Then the HTTP response status should be 201
And the HTTP response body should match "reply.json"
And I save the HTTP response field "$.id" as "number"
And I save the HTTP response field "$.note" as "note"
And the saved values are intact`, ""},
		{"fixture options", list + `Then the HTTP response body should match "partial.yaml"`, ""},
		{"nested", list + `Then the HTTP response body should match "pattern.json"
And I save the HTTP response field "$.items[0].id" as "number"
And I save the HTTP response field "$.items[0].note" as "note"
And the saved values are intact
And the HTTP response field "$.items[0].id" should equal "${number}"
And the HTTP response field "$.items[*].note" should equal "${note}"
And the HTTP response field "$.status" should equal "DECLINED"`, ""},
		{"precise mismatch", list + `Then I save the HTTP response field "$.items[0].id" as "number"
And the HTTP response field "$.items[1].id" should equal "${number}"`, "$.items[1].id: value mismatch"},
		{"secret number", list + `Then I save the HTTP response field "$.items[0].id" as "number"
And the HTTP response field "$.token" should equal "${number}"`, "$.token: value mismatch"},
		{"literal field", list + `Then the HTTP response field "$.status" should equal "#{ignore}"`, "$.status: value mismatch"},
		{"literal placeholder", list + `Then I save the HTTP response field "$.marker" as "marker"
And the HTTP response body should match "literal.json"`, "$.status: value mismatch"},
		{"multiple", list + `Then I save the HTTP response field "$.items[*].id" as "number"`, "expected one match, got 2"},
		{"xml", receipt + `Then the HTTP response field "/receipt/@code" should equal "OK"
And the HTTP response field "/receipt/line[1]/text()" should equal "A & B"
And I save the HTTP response field "/receipt/line[2]" as "line"
And the HTTP response field "/receipt/line[2]/text()" should equal "${line}"`, ""},
		{"missing xml", receipt + `Then I save the HTTP response field "/receipt/@missing" as "code"`, "missing HTTP response field"},
		{"multiple xml", receipt + `Then the HTTP response field "/receipt/line" should equal "ABC"`, "expected one match, got 2"},
		{"invalid xml", send + `Then the HTTP response field "/receipt" should equal "OK"`, "HTTP response XPath"},
		{"missing placeholder", list + `Then the HTTP response field "$.status" should equal "${unknown}"`, "missing field"},
		{"invalid selector", list + `Then the HTTP response field "items" should equal "OK"`, "unsupported HTTP response selector"},
		{"no response", `Then the HTTP response field "/receipt" should equal "OK"`, "no HTTP response"},
		{"isolated", "Then the HTTP response status should be 201", "no HTTP response"},
		{"redirect", `When I send an HTTP request to "redirect" using "item.json"
Then the HTTP response status should be 307`, ""},
		{"too large", `When I send an HTTP request to "large" using "item.json"`, "exceeds"},
		{"denied", `When I send an HTTP request to "denied" using "item.json"
Then the HTTP response status should be 201`, "expected HTTP status 201, got 401"},
		{"unknown", `When I send an HTTP request to "unknown" using "item.json"`, "unknown HTTP endpoint"},
		{"absent", send + `Then I save the HTTP response field "$.missing" as "note"`, "missing HTTP response field"},
		{"unsupported", send + `Then I save the HTTP response field "$..id" as "note"`, "unsupported HTTP response selector"},
		{"malformed", `When I send an HTTP request to "denied" using "item.json"
Then the HTTP response body should match "reply.json"`, "invalid HTTP response JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			feature := "Feature: HTTP\nScenario: test\nGiven I generate a UUID as \"id\"\n" + tc.steps
			s := godog.TestSuite{
				ScenarioInitializer: func(sc *godog.ScenarioContext) {
					suite.Register(sc)
					sc.Step("^the saved values are intact$", func(ctx context.Context) error {
						state, _ := stepport.FromContext(ctx)
						id, _ := state.Get("number")
						note, found := state.Get("note")
						if id != json.Number("9007199254740993") || !found || note != nil {
							t.Error("expected precise number and explicit null")
						}
						return nil
					})
				},
				Options: &godog.Options{Strict: true, Concurrency: 1, Format: "progress", Output: &output, NoColors: true,
					FeatureContents: []godog.Feature{{Name: "test.feature", Contents: []byte(feature)}},
				},
			}
			code := s.Run()
			if strings.Contains(output.String(), secret) || strings.Contains(output.String(), "private-body") || strings.Contains(output.String(), "73718246") {
				t.Fatal("diagnostic disclosed private data")
			}
			if (code == 0) != (tc.wantError == "") || !strings.Contains(output.String(), tc.wantError) {
				t.Fatalf("expected error %q, got status %d: %s", tc.wantError, code, &output)
			}
		})
	}
}
