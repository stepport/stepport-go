package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

func TestRequestResources(t *testing.T) {
	type request struct{ media, body, limit, flag string }
	var mu sync.Mutex
	var received []request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Path != "/items/7" || r.Header.Get("X-Literal") != "${unknown}" {
			t.Error("failed to read request or incorrect template expansion")
		}
		mu.Lock()
		received = append(received, request{
			r.Header.Get("Content-Type"), string(body), r.Header.Get("X-Limit"), r.Header.Get("X-Flag"),
		})
		mu.Unlock()
		writeResponse(t, w, `{"id":9007199254740993}`)
	}))
	defer server.Close()

	dir := t.TempDir()
	t.Setenv("HEADER_LITERAL", "${unknown}")
	t.Setenv("INVALID_HEADER", "private-marker\r\nInjected: value")
	for name, contents := range map[string]string{
		"request.yaml": "price: 4.5001\nid: ${values.id}",
		"reply.yml":    "id: 9007199254740993",
		"note.txt":     "hello ${values.note}",
		"stepport.yaml": fmt.Sprintf(`fixtures: %q
httpclient:
  baseURL: %s
  endpoints:
    create: {method: POST, path: "/items/${values.index}"}
  headers:
    X-Limit: default
    X-Literal: "${env.HEADER_LITERAL}"
`, dir, server.URL),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	suite := stepport.New(stepport.WithConfig(filepath.Join(dir, "stepport.yaml")))
	suite.Use(New())
	if err := suite.Validate(); err != nil {
		t.Fatal(err)
	}
	run := func(t *testing.T, steps, diagnostic string) {
		t.Helper()
		var out bytes.Buffer
		feature := "Feature: Request resources\nScenario: Send\n" + steps + "\n"
		runner := godog.TestSuite{
			ScenarioInitializer: func(sc *godog.ScenarioContext) {
				suite.Register(sc)
				sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
					state, _ := stepport.FromContext(ctx)
					return ctx, state.Set("values", map[string]any{
						"id": json.Number("9007199254740993"), "index": 7, "flag": true, "note": "A & B", "empty": nil,
					})
				})
			},
			Options: &godog.Options{
				Strict: true, Concurrency: 1, Format: "progress", Output: &out, NoColors: true,
				FeatureContents: []godog.Feature{{Name: "request.feature", Contents: []byte(feature)}},
			},
		}
		code := runner.Run()
		if strings.Contains(out.String(), "private-marker") {
			t.Fatal("raw header in diagnostic")
		}
		if (code == 0) != (diagnostic == "") || !strings.Contains(out.String(), diagnostic) {
			t.Fatalf("expected %q, got %d: %s", diagnostic, code, &out)
		}
	}

	run(t, `Given I set the HTTP request headers
  | name    | value          |
  | x-limit | ${values.id}   |
  | X-Flag  | ${values.flag} |
When I send an HTTP request to "create" with body
  """json
  {"id":"${values.id}"}
  """
Then the HTTP response body should match "reply.yml"
When I send an HTTP request to "create" using "request.yaml"
And I send an HTTP request to "create" with body
  """xml
  <note>${values.note}</note>
  """
And I send an HTTP request to "create" using "note.txt"
Given I set the HTTP request headers
  | name    | value |
  | X-Limit | stale |
Scenario: Fresh headers
When I send an HTTP request to "create" with body
  """text/plain
  fresh
  """`, "")

	const inline = `When I send an HTTP request to "create" with body
`
	const header = `Given I set the HTTP request headers
  | name | value |
`
	for _, tc := range []struct{ name, steps, want string }{
		{"missing body", inline, "Doc String"},
		{"missing media type", inline + "  \"\"\"\n  {}\n  \"\"\"", "media type"},
		{"unexpected table", inline + "  | x |\n  | y |", "Doc String"},
		{"unexpected attachment", `When I send an HTTP request to "create" using "request.yaml"
  """json
  {}
  """`, "unexpected argument"},
		{"no table", "Given I set the HTTP request headers", "Data Table"},
		{"wrong columns", "Given I set the HTTP request headers\n  | value | name |\n  | 1 | X-ID |", "columns"},
		{"duplicate", header + "  | X-ID | 1 |\n  | x-id | 2 |", "duplicate"},
		{"invalid name", header + "  | X ID | 1 |", "header name"},
		{"managed header", header + "  | Host | example.org |", "header name"},
		{"null", header + "  | X-ID | ${values.empty} |", "non-null scalar"},
		{"object", header + "  | X-ID | ${values} |", "non-null scalar"},
		{"invalid value", header + "  | Authorization | ${env.INVALID_HEADER} |", "invalid HTTP header value"},
		{"missing file", `When I send an HTTP request to "create" using "absent.json"`, "absent.json"},
	} {
		t.Run(tc.name, func(t *testing.T) { run(t, tc.steps, tc.want) })
	}
	want := []request{
		{"application/json", `{"id":9007199254740993}`, "9007199254740993", "true"},
		{"application/json", `{"id":9007199254740993,"price":4.5001}`, "default", ""},
		{"application/xml", "<note>A &amp; B</note>", "default", ""},
		{"text/plain; charset=utf-8", "hello A & B", "default", ""},
		{"text/plain; charset=utf-8", "fresh", "default", ""},
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(received, want) {
		t.Fatalf("got %+v, want %+v", received, want)
	}
}

func TestHeaderDefaults(t *testing.T) {
	if err := (config{Timeout: 1, Headers: map[string]string{"bad name": "value"}}).validate(); err == nil {
		t.Error("invalid configured header name accepted")
	}
	state := new(stepport.Scenario)
	headers := make(http.Header)
	defaults := map[string]string{"x-id": "${missing}"}
	if err := applyHeaders(state, headers, defaults, map[string]string{"X-Id": "override"}); err != nil || headers.Get("X-ID") != "override" {
		t.Errorf("overridden default evaluated or applied: %v", err)
	}
	if err := applyHeaders(state, headers, defaults, nil); err == nil {
		t.Error("missing default placeholder accepted")
	}
	defaults["x-id"] = "private-marker\r\nInjected: value"
	if err := applyHeaders(state, headers, defaults, nil); err == nil || strings.Contains(err.Error(), "private-marker") {
		t.Error("unsafe default accepted or leaked")
	}
}
