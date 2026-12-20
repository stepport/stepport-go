package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func serveHealth(t *testing.T, status int) *atomic.Int64 {
	t.Helper()
	clearOverrides(t)
	t.Chdir("../../examples/http")
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/health" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if status != http.StatusOK {
			w.Header().Set("Set-Cookie", "session=private-cookie")
			http.Error(w, "private-response", status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, `{"status":"UP"}`); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("EXAMPLE_URL", server.URL)
	return &calls
}

func TestRunHTTPExample(t *testing.T) {
	t.Run("healthy", func(t *testing.T) {
		calls := serveHealth(t, http.StatusOK)
		var out, diag strings.Builder
		code := run([]string{"run"}, &out, &diag)
		if code != 0 || calls.Load() != 1 || out.String() != "Passed 1 scenario, 3 steps.\n" || diag.Len() != 0 {
			t.Fatalf("exit %d, requests %d, stdout %q, stderr %q", code, calls.Load(), out.String(), diag.String())
		}
	})
	t.Run("unavailable", func(t *testing.T) {
		calls := serveHealth(t, http.StatusServiceUnavailable)
		var out, diag strings.Builder
		code := run([]string{"run"}, &out, &diag)
		msg := diag.String()
		if code != 1 || calls.Load() != 1 || out.Len() != 0 || !strings.Contains(msg, "health.feature") ||
			!strings.Contains(msg, "httpclient.status") || strings.Contains(msg, "private-") {
			t.Fatalf("exit %d, requests %d, stdout %q, stderr %q", code, calls.Load(), out.String(), msg)
		}
	})
}

func TestRunSelection(t *testing.T) {
	calls := serveHealth(t, http.StatusOK)
	path := filepath.Join(t.TempDir(), "selection.feature")
	writeFile(t, path, `Feature: Service health
  Background:
    When I send an HTTP request to "health"
  @status
  Scenario: Check the status
    Then the HTTP response status should be 200
  @expected-failure
  Scenario: Missing table
    Given I set the HTTP request headers
  @body
  Scenario: Check the body
    Then the HTTP response body should match "health.json"
`)
	for _, tc := range []struct {
		name string
		args []string
		hits int64
		out  string
		err  string
	}{
		{"default exclusion", []string{"run", path}, 2, "Passed 2 scenarios, 4 steps.\n", ""},
		{"one tag", []string{"run", "--tags", "@status", path}, 1, "Passed 1 scenario, 2 steps.\n", ""},
		{"empty", []string{"run", "--tags", "@missing", path}, 0, "", "no scenarios selected"},
		{"preflight all", []string{"run", "--tags", "@status,@expected-failure", path}, 0, "", "Data Table"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diag strings.Builder
			before := calls.Load()
			code := run(tc.args, &out, &diag)
			if got := calls.Load() - before; got != tc.hits {
				t.Errorf("sent %d requests, want %d", got, tc.hits)
			}
			if out.String() != tc.out {
				t.Errorf("stdout %q, want %q", out.String(), tc.out)
			}
			if tc.err == "" {
				if code != 0 || diag.Len() != 0 {
					t.Fatalf("expected success, got exit %d, stderr %q", code, diag.String())
				}
			} else if code != 1 || !strings.Contains(diag.String(), tc.err) {
				t.Fatalf("expected %q, got exit %d, stderr %q", tc.err, code, diag.String())
			}
		})
	}
}

func TestRunUsesCheckedInputs(t *testing.T) {
	calls := serveHealth(t, http.StatusOK)
	path := filepath.Join(t.TempDir(), "test.feature")
	writeFile(t, path, `Feature: Snapshot
  Scenario: Health
    When I send an HTTP request to "health"
    Then the HTTP response status should be 200
`)
	selected, err := prepare("stepport.yaml", "~@expected-failure", []string{path})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, "invalid")
	t.Setenv("EXAMPLE_URL", "invalid")
	if _, err := selected.execute(t.Context()); err != nil || calls.Load() != 1 {
		t.Fatalf("expected one request from validated inputs, got %d, %v", calls.Load(), err)
	}
}

func TestOverlappingPaths(t *testing.T) {
	calls := serveHealth(t, http.StatusOK)
	for _, command := range []string{"check", "run"} {
		var out, diag strings.Builder
		code := run([]string{command, "features", "./features/health.feature"}, &out, &diag)
		if code != 1 || calls.Load() != 0 || out.Len() != 0 || !strings.Contains(diag.String(), "duplicate feature file") {
			t.Fatalf("%s: exit %d, requests %d, stdout %q, stderr %q", command, code, calls.Load(), out.String(), diag.String())
		}
	}
}

func TestRunStopsAtFirstFailure(t *testing.T) {
	calls := serveHealth(t, http.StatusServiceUnavailable)
	path := filepath.Join(t.TempDir(), "outline.feature")
	writeFile(t, path, `Feature: Responses
  Scenario Outline: Check service
    When I send an HTTP request to "health"
    Then the HTTP response status should be <status>
    Examples:
      | status |
      | 200    |
      | 503    |
`)
	var out, diag strings.Builder
	if code := run([]string{"run", path + ":2"}, &out, &diag); code != 2 || calls.Load() != 0 || !strings.Contains(diag.String(), "--tags") {
		t.Fatalf("unsafe line selection, got exit %d and %d requests", code, calls.Load())
	}
	diag.Reset()
	code := run([]string{"run", path}, &out, &diag)
	if code != 1 || calls.Load() != 1 || out.Len() != 0 || !strings.Contains(diag.String(), "outline.feature:4: httpclient.status failed") {
		t.Fatalf("exit %d, requests %d, stdout %q, stderr %q", code, calls.Load(), out.String(), diag.String())
	}
}

func TestRunMockCleanup(t *testing.T) {
	clearOverrides(t)
	for _, tc := range []struct {
		name                          string
		cancel, failStep, failCleanup bool
	}{
		{name: "success"},
		{name: "assertion", failStep: true},
		{name: "cancel request", cancel: true},
		{name: "cleanup alone", failCleanup: true},
		{name: "both failures", failStep: true, failCleanup: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var mu sync.Mutex
			var id string
			var removed, queried bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch {
				case r.Method == "POST" && r.URL.Path == "/__admin/mappings":
					var mapping struct{ ID string }
					if err := json.NewDecoder(r.Body).Decode(&mapping); err != nil || mapping.ID == "" {
						t.Error("missing mapping ID")
					}
					id = mapping.ID
					w.WriteHeader(http.StatusCreated)
				case r.Method == "GET" && r.URL.Path == "/health":
					if tc.cancel {
						cancel()
						<-r.Context().Done()
					} else if tc.failStep {
						w.WriteHeader(http.StatusServiceUnavailable)
					}
				case r.Method == "DELETE" && r.URL.Path == "/__admin/mappings/"+id:
					removed = true
					if tc.failCleanup {
						http.Error(w, "private-admin-data", http.StatusInternalServerError)
					}
				case r.Method == "GET" && r.URL.Path == "/__admin/requests" && r.URL.Query().Get("matchingStub") == id:
					queried = true
					_, _ = io.WriteString(w, `{"requests":[]}`)
				default:
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			t.Setenv("SERVICE_URL", server.URL)
			writeFile(t, "test.yaml", `httpclient:
  baseURL: "${env.SERVICE_URL}"
  endpoints:
    health: {method: GET, path: /health}
httpmock:
  providers:
    upstream: {type: wiremock, url: "${env.SERVICE_URL}"}
  mocks:
    probe:
      provider: upstream
      request: {method: GET, path: /probe}
      response: {status: 200}
`)
			writeFile(t, "test.feature", `Feature: Cleanup
  Scenario: Verify service
    Given the HTTP mock "probe" is enabled
    When I send an HTTP request to "health"
    Then the HTTP response status should be 200
`)
			selected, err := prepare("test.yaml", "~@expected-failure", []string{"test.feature"})
			if err != nil {
				t.Fatal(err)
			}
			selected.details = true
			results, err := selected.execute(ctx)
			if err != nil {
				detail := detailedError(selected, results, err)
				if detail.Cancelled != tc.cancel || detail.CleanupFailed != tc.failCleanup ||
					strings.Contains(detail.Error(), "private") || (detail.Step == "httpclient.status") != tc.failStep {
					t.Fatalf("unexpected detailed failure: %v", detail)
				}
			}
			var report strings.Builder
			if writeErr := writeJUnit(&report, selected, results, err); writeErr != nil {
				t.Fatal(writeErr)
			}
			cases := parseReport(t, report.String())
			if len(cases) != 1 || strings.Contains(report.String(), "private") {
				t.Fatalf("expected one redacted case, got %+v", cases)
			}
			outcome := cases[0].Outcome
			switch {
			case tc.cancel || tc.failCleanup:
				if len(outcome) != 1 || outcome[0].XMLName.Local != "error" ||
					strings.Contains(outcome[0].Message, "cancelled") != tc.cancel ||
					strings.Contains(outcome[0].Message, "cleanup failed") != tc.failCleanup ||
					strings.Contains(outcome[0].Message, "httpclient.status") != tc.failStep {
					t.Fatalf("unexpected infrastructure error: %+v", outcome)
				}
			case tc.failStep:
				if len(outcome) != 1 || outcome[0].XMLName.Local != "failure" {
					t.Fatalf("expected failure, got %+v", outcome)
				}
			default:
				if len(outcome) != 0 {
					t.Fatalf("expected pass, got %+v", outcome)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if id == "" || !removed || !queried {
				t.Fatalf("expected targeted cleanup, removed=%t queried=%t, error %v", removed, queried, err)
			}
			if tc.cancel != errors.Is(err, context.Canceled) || (err != nil) != (tc.cancel || tc.failCleanup || tc.failStep) {
				t.Fatalf("unexpected result: %v", err)
			}
			if err != nil && (strings.Contains(err.Error(), "private") ||
				strings.Contains(err.Error(), "cleanup failed") != tc.failCleanup ||
				strings.Contains(err.Error(), "httpclient.status") != tc.failStep) {
				t.Fatalf("unexpected failure details: %v", err)
			}
		})
	}
}
