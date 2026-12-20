package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunHTTPAttempts(t *testing.T) {
	clearOverrides(t)
	t.Chdir(t.TempDir())
	var hits atomic.Int64
	stopped := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "Bearer private-token" {
			t.Error("missing request credential")
		}
		w.Header().Set("X-Receipt", "private-receipt")
		switch r.URL.Path {
		case "/private-stall", "/private-prefix":
			w.Header().Set("Content-Length", "32")
			w.WriteHeader(http.StatusOK)
			if r.URL.Path == "/private-prefix" {
				_, _ = io.WriteString(w, "PA")
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				stopped <- r.URL.Path
			case <-time.After(5 * time.Second):
				t.Error("the client left the handler running")
			}
		case "/private-short":
			w.Header().Set("Content-Length", "32")
			_, _ = io.WriteString(w, "private-partial")
		case "/private-ok":
			w.WriteHeader(http.StatusNoContent)
		case "/private-denied":
			http.Error(w, "private-denied", http.StatusUnauthorized)
		case "/private-unavailable":
			http.Error(w, "private-unavailable", http.StatusServiceUnavailable)
		default:
			t.Error("unexpected target")
		}
	}))
	defer server.Close()
	t.Setenv("SERVICE_URL", server.URL)
	t.Setenv("SERVICE_TOKEN", "private-token")
	writeFile(t, "stepport.yaml", `httpclient:
  baseURL: "${env.SERVICE_URL}"
  timeout: 3s
  headers:
    Authorization: "Bearer ${env.SERVICE_TOKEN}"
`)
	const cancel = `When I attempt an HTTP request to "GET /private-prefix" and cancel after 2 body bytes
`
	for _, tc := range []struct {
		name, steps, stoppedPath string
		calls                    int64
		wantCode                 int
	}{
		{"timeout", `When I attempt an HTTP request to "GET /private-stall" with timeout "500ms"
Then the HTTP attempt should fail with "timeout" during "body read"
And the HTTP attempt should finish within "1500ms"`, "/private-stall", 1, 0},
		{"cancel and recover", cancel + `Then the HTTP attempt should fail with "cancelled" during "body read"
When I send an HTTP request to "GET /private-ok"
Then the HTTP response status should be 204`, "/private-prefix", 2, 0},
		{"wrong expectation stops scenario", cancel + `Then the HTTP attempt should fail with "timeout" during "body read"
When I send an HTTP request to "GET /private-ok"`, "/private-prefix", 1, 1},
		{"truncated", `When I attempt an HTTP request to "GET /private-short" with timeout "2s"
Then the HTTP attempt should fail with "incomplete body" during "body read"`, "", 1, 0},
		{"partial data hidden", `When I attempt an HTTP request to "GET /private-short" with timeout "2s"
Then the HTTP attempt should fail with "timeout" during "body read"`, "", 1, 1},
		{"4xx is a response", `When I attempt an HTTP request to "GET /private-denied" with timeout "2s"
Then the HTTP response status should be 401
And the HTTP attempt should fail with "timeout" during "before headers"`, "", 1, 1},
		{"unauthorized before cancellation", `When I attempt an HTTP request to "GET /private-denied" and cancel after 2 body bytes
Then the HTTP response status should be 401
And the HTTP attempt should fail with "cancelled" during "body read"`, "", 1, 1},
		{"5xx is a response", `When I attempt an HTTP request to "GET /private-unavailable" with timeout "2s"
Then the HTTP response status should be 503
And the HTTP attempt should fail with "connection lost" during "before headers"`, "", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, "attempt.feature", "Feature: private-name\nScenario: private-scenario\n"+tc.steps+"\n")
			previous := hits.Load()
			var diagnostic string
			if tc.wantCode != 0 {
				diagnostic = "httpclient.failure failed"
			}
			cases := readJUnitRun(t, tc.wantCode, diagnostic, "attempt.feature")
			if len(cases) != 1 || len(cases[0].Outcome) != tc.wantCode || hits.Load()-previous != tc.calls {
				t.Fatalf("unexpected calls or results: %d, %+v", hits.Load()-previous, cases)
			}
			if tc.wantCode != 0 {
				result := cases[0].Outcome[0]
				if result.XMLName.Local != "failure" || !strings.Contains(result.Message, diagnostic) {
					t.Fatalf("missing failure location in %+v", result)
				}
			}
			if tc.stoppedPath != "" {
				select {
				case path := <-stopped:
					if path != tc.stoppedPath {
						t.Fatal("unexpected request stopped")
					}
				case <-time.After(2 * time.Second):
					t.Fatal("handler did not observe cancellation")
				}
			}
		})
	}
}
