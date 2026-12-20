package httpclient

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

// These scenarios use the registered steps. The servers and metadata checks
// inspect what was actually sent independently of the response assertions.
func TestHTTPTransport(t *testing.T) {
	const secret = "synthetic-private-marker"
	var foreignCalls, replayed atomic.Int32
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignCalls.Add(1)
		if r.URL.Path != "/public" || r.Method != "GET" || r.Header.Get("Authorization") != "" ||
			r.Header.Get("Cookie") != "" || r.Header.Get("X-Private") != "" || r.Header.Get("Referer") != "" {
			t.Error("unexpected cross-origin request or forwarded credential")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer foreign.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/anonymous" && (r.Header.Get("Authorization") != "Bearer "+secret || r.Header.Get("X-Private") != secret) {
			t.Error("missing credentials on configured origin")
		}
		switch r.URL.Path {
		case "/api/anonymous":
			if r.Header.Get("Authorization") != "" || r.Header.Get("Accept-Encoding") != "" || r.Header.Get("Content-Type") != "" || r.Header.Get("Cookie") != "locale=pt-BR" || r.URL.RawQuery != "lang=pt-BR&v=a%2Fb&v=b" {
				t.Error("request options were not applied to the wire")
			}
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.SetCookie(w, &http.Cookie{Name: "locale", Value: "pt-BR"})
			w.WriteHeader(http.StatusUnauthorized)
		case "/api/items/a/b ?#":
			if r.URL.EscapedPath() != "/api/items/a%2Fb%20%3F%23" || r.URL.RawQuery != "" || r.Header.Get("Cookie") != "" {
				t.Error("path parameter changed URL structure or inherited pending options")
			}
			w.WriteHeader(http.StatusNoContent)
		case "/api/cross":
			if r.Header.Get("Cookie") != "session="+secret {
				t.Error("missing original cookie")
			}
			http.Redirect(w, r, foreign.URL+"/forbidden", http.StatusTemporaryRedirect)
		case "/api/start":
			http.Redirect(w, r, "/api/end", http.StatusTemporaryRedirect)
		case "/api/end":
			body, err := io.ReadAll(r.Body)
			if err != nil || r.Method != "PUT" || string(body) != "same body" {
				t.Error("same-origin 307 changed method or body")
			}
			replayed.Add(1)
			w.WriteHeader(http.StatusCreated)
		case "/api/slow":
			<-r.Context().Done()
		case "/api/short":
			w.Header().Set("Content-Length", "100")
			writeResponse(t, w, secret)
		case "/api/drop":
			if !r.Close {
				t.Error("explicit attempt should use a private connection")
			}
			panic(http.ErrAbortHandler)
		case "/api/too-large":
			writeResponse(t, w, strings.Repeat("x", maxResponseBytes+1))
		case "/api/loop":
			http.Redirect(w, r, "/api/loop", http.StatusFound)
		case "/api/values":
			w.Header().Add("X-Value", secret)
			w.Header().Add("X-Value", "other")
			http.SetCookie(w, &http.Cookie{Name: "session", Value: secret})
			w.Header().Set("X-Private", secret)
			writeResponse(t, w, " ")
		default:
			t.Error("unexpected route")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	t.Setenv("CREDENTIAL", secret)
	t.Setenv("OTHER_URL", foreign.URL)
	t.Setenv("SERVER_URL", server.URL)
	path := filepath.Join(t.TempDir(), "stepport.yaml")
	cfg := fmt.Sprintf(`httpclient:
  baseURL: %s/api/
  followRedirects: true
  headers:
    Authorization: "Bearer ${env.CREDENTIAL}"
    X-Private: "${env.CREDENTIAL}"
  endpoints:
    item: {method: GET, path: "/items/${id}"}
    inspect: {method: GET, path: /start, followRedirects: false}
    slow: {method: GET, path: /slow, timeout: 50ms}
`, server.URL)
	if err := os.WriteFile(path, []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	suite := stepport.New(stepport.WithConfig(path))
	suite.Use(New())
	if err := suite.Validate(); err != nil {
		t.Fatal(err)
	}

	const values = "When I send an HTTP request to \"GET /values\"\n"
	const truncate = `When I attempt an HTTP request to "GET /short" with timeout "2s"
`
	const failed = `Then the HTTP attempt should fail with "incomplete body" during "body read"`
	for _, tc := range []struct{ name, steps, diagnostic string }{
		{"options", `Given I remove the HTTP request header "authorization"
And I remove the HTTP request header "Accept-Encoding"
And I set the HTTP request query parameters
  | name | value |
  | v    | a/b   |
  | v    | b     |
And I set the HTTP request cookies
  | name   | value |
  | locale | pt-BR |
And I name the next HTTP request "challenge"
When I send an HTTP request to "GET /anonymous?v=old&lang=pt-BR"
Then the HTTP response status should be 401
When I send an HTTP request to "item"
Then the HTTP response body should be empty
When I send an HTTP request to "GET ${env.SERVER_URL}/api/items/${id}"
Then the HTTP response status should be 204
When I select the HTTP response for "challenge"
Then the HTTP response cookie "locale" should equal "pt-BR"
And the HTTP response header "www-authenticate" should equal "Bearer"
And the HTTP response time should be within "5s"
And the exchanges are isolated`, ""},
		{"redirects", `Given I set the HTTP request cookies
  | name    | value             |
  | session | ${env.CREDENTIAL} |
When I send an HTTP request to "POST /cross" with body
  """text
  do not forward
  """
Then the HTTP response status should be 307
When I send an HTTP request to "GET ${env.OTHER_URL}/public"
Then the HTTP response status should be 204
When I send an HTTP request to "inspect"
Then the HTTP response status should be 307
When I send an HTTP request to "PUT /start" with body
  """text
  same body
  """
Then the HTTP response status should be 201`, ""},
		{"timeout", `When I send an HTTP request to "slow"`, "timed out"},
		{"ordinary truncation", `When I send an HTTP request to "GET /short"`, "read response"},
		{"clear the selected response", values + truncate + failed + `
Then the HTTP response status should be 200`, "no HTTP response"},
		{"failed attempt not selectable", `Given I name the next HTTP request "interrupted"
` + truncate + failed + `
When I select the HTTP response for "interrupted"`, "unknown HTTP request name"},
		{"explicit selection clears the attempt", `Given I name the next HTTP request "saved"
` + values + truncate + failed + `
When I select the HTTP response for "saved"
Then the HTTP response status should be 200
And the HTTP attempt should finish within "1s"`, "no current HTTP attempt"},
		{"send clears the attempt", truncate + failed + "\n" + values + failed, "no current HTTP attempt"},
		{"connection lost", `When I attempt an HTTP request to "GET /drop" with timeout "2s"
Then the HTTP attempt should fail with "connection lost" during "before headers"
And the HTTP attempt should finish within "2s"
When I send an HTTP request to "item"
Then the HTTP response status should be 204`, ""},
		{"configured deadline", `When I attempt an HTTP request to "slow" with timeout "2s"
Then the HTTP attempt should fail with "timeout" during "before headers"
And the HTTP attempt should finish within "1500ms"`, ""},
		{"unsupported redirect loop", `When I attempt an HTTP request to "GET /loop" with timeout "2s"`, "send request"},
		{"size remains bounded", `When I attempt an HTTP request to "GET /too-large" with timeout "2s"`, "exceeds 1048576 bytes"},
		{"unknown endpoint", `When I attempt an HTTP request to "unknown" with timeout "2s"`, "unknown HTTP endpoint"},
		{"wrong phase", truncate + `Then the HTTP attempt should fail with "incomplete body" during "before headers"`, "got incomplete body during body read after"},
		{"unknown kind", truncate + `Then the HTTP attempt should fail with "reset" during "body read"`, "expected timeout"},
		{"unknown phase", truncate + `Then the HTTP attempt should fail with "timeout" during "unknown"`, "expected before headers"},
		{"missing attempt", failed, "no current HTTP attempt"},
		{"unexpected argument", truncate + failed + `
  | unexpected |`, "unexpected argument"},
		{"invalid time limit", truncate + `Then the HTTP attempt should finish within "0s"`, "positive duration"},
		{"invalid timeout", `When I attempt an HTTP request to "item" with timeout "0s"`, "positive HTTP attempt"},
		{"invalid cancellation point", `When I attempt an HTTP request to "item" and cancel after 0 body bytes`, "cancellation point"},
		{"completed response", `When I attempt an HTTP request to "item" and cancel after 1 body bytes
Then the HTTP response status should be 204
And the HTTP attempt should fail with "cancelled" during "body read"`, "completed response"},
		{"loop", `When I send an HTTP request to "GET /loop"`, "send request"},
		{"multiple headers", values + `Then the HTTP response header "X-Value" should equal "other"`, "expected one value, got 2"},
		{"missing cookie", values + `Then the HTTP response cookie "missing" should equal "x"`, "expected one value, got 0"},
		{"cookie mismatch", values + `Then the HTTP response cookie "session" should equal "x"`, "value mismatch"},
		{"header mismatch", values + `Then the HTTP response header "X-Private" should equal "x"`, "value mismatch"},
		{"space is not empty", values + `Then the HTTP response body should be empty`, "size in bytes was 1"},
		{"byte limit", values + `Then the HTTP response body should be at most 0 bytes`, "at most 0 bytes, got 1"},
		{"time limit", values + `Then the HTTP response time for "completion" should be at least "1h"`, "at least 1h0m0s, got"},
		{"missing body sample", `When I send an HTTP request to "item"
Then the HTTP response time for "first body byte" should be at most "1s"`, "unavailable for an empty body"},
		{"size table", values + `Then the HTTP response body should be 1 bytes
  | unexpected |`, "unexpected argument"},
		{"timing document", values + `Then the HTTP response time for "headers" should be at least "0s"
  """text
  unexpected
  """`, "unexpected argument"},
		{"extra body", `When I send an HTTP request to "item"
  """text
  unexpected
  """`, "unexpected argument"},
		{"invalid query", `When I send an HTTP request to "GET /items?x=%ZZ"`, "invalid query"},
		{"credentials", `When I send an HTTP request to "GET https://user:${env.CREDENTIAL}@example.test/"`, "invalid HTTP(S)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			runner := godog.TestSuite{
				ScenarioInitializer: func(sc *godog.ScenarioContext) {
					suite.Register(sc)
					sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
						state, _ := stepport.FromContext(ctx)
						if len(History(ctx)) != 0 {
							t.Error("previous scenario history visible")
						}
						return ctx, state.Set("id", "a/b ?#")
					})
					sc.Step("^the exchanges are isolated$", func(ctx context.Context) error {
						h := History(ctx)
						if len(h) != 3 || h[0].Name != "challenge" || h[0].Status != 401 || h[1].Endpoint != "item" ||
							h[2].Name != "" || h[2].Endpoint != "" || h[2].Status != 204 || h[2].Elapsed <= 0 || h[2].Method != "GET" {
							t.Error("unexpected history metadata")
						}
						return nil
					})
				},
				Options: &godog.Options{DefaultContext: t.Context(), Strict: true, Concurrency: 1, Format: "progress", NoColors: true, Output: &out,
					FeatureContents: []godog.Feature{{Name: "transport.feature", Contents: []byte("Feature: Transport\nScenario: Request\n" + tc.steps)}}},
			}
			code := runner.Run()
			if strings.Contains(out.String(), secret) || strings.Contains(out.String(), foreign.URL) {
				t.Fatal("disclosed credentials or a resolved target")
			}
			if (code == 0) != (tc.diagnostic == "") || !strings.Contains(out.String(), tc.diagnostic) {
				t.Fatalf("expected %q, got code %d: %s", tc.diagnostic, code, &out)
			}
		})
	}
	if foreignCalls.Load() != 1 || replayed.Load() != 1 {
		t.Error("unexpected redirect count")
	}
}

func TestDirectTargets(t *testing.T) {
	sc := new(stepport.Scenario)
	client := client{cfg: config{Timeout: time.Second}}
	for _, target := range []string{"GET /path", "GET //other.test", "GET file:///etc", "GET http://host/path#fragment", "GET https://host/../item", "GET http://host/%2e", "GET http://host/bad%zz", "GET https://host?a=${id}", "GET http://host/${missing}", " POST /"} {
		if _, err := client.target(sc, target); err == nil {
			t.Errorf("invalid target accepted: %s", target)
		}
	}
	if got, err := client.target(sc, "GET https://example.test?a=b"); err != nil || got.address != "https://example.test?a=b" {
		t.Errorf("direct target: %v, %v", got, err)
	}
}
