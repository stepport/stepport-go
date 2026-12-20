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
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

func runConcurrentFeature(t *testing.T, base, steps, want string) {
	t.Helper()
	dir := t.TempDir()
	cfg := fmt.Sprintf("fixtures: %q\nhttpclient:\n  baseURL: %q\n  followRedirects: true\n  headers: {X-Private: \"${env.GROUP_SECRET}\"}\n", dir, base)
	if err := os.WriteFile(filepath.Join(dir, "stepport.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "left.json"), []byte(`{"side":"left"}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GROUP_SECRET", "private-marker")
	suite := stepport.New(stepport.WithConfig(filepath.Join(dir, "stepport.yaml")))
	suite.Use(New())
	var out bytes.Buffer
	runner := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			suite.Register(sc)
			sc.Step("^responses retain declaration order$", func(ctx context.Context) error {
				history := History(ctx)
				if len(history) != 2 || history[0].Name != "left" || history[0].Status != 201 ||
					history[1].Name != "right" || history[1].Status != 409 {
					return errors.New("history lost group order")
				}
				return nil
			})
		},
		Options: &godog.Options{DefaultContext: t.Context(), Strict: true, Concurrency: 1, Format: "progress", NoColors: true, Output: &out,
			FeatureContents: []godog.Feature{{Name: "concurrent.feature", Contents: []byte("Feature: Concurrent\nScenario: Requests\n" + steps)}}},
	}
	code := runner.Run()
	if strings.Contains(out.String(), "private-marker") || strings.Contains(out.String(), base) {
		t.Fatal("request data leaked")
	}
	if (code == 0) != (want == "") || !strings.Contains(out.String(), want) {
		t.Fatalf("expected %q, got code %d: %s", want, code, &out)
	}
}

func TestConcurrentOverlap(t *testing.T) {
	var calls atomic.Int32
	together, right := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		side := strings.TrimPrefix(r.URL.Path, "/")
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != "POST" || r.Header.Get("X-Side") != side ||
			r.Header.Get("X-Private") != "private-marker" || string(body) != `{"side":"`+side+`"}` || r.Header.Get("Content-Type") != "application/json" {
			t.Error("incorrect per-request headers, method or JSON body")
		}
		if calls.Add(1) == 2 {
			close(together)
		}
		// A sequential sender cannot get either response. Return the second
		// member first and ensure history still uses the input order.
		select {
		case <-together:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("X-Side", side)
		if side == "right" {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write(body)
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error("cannot flush second response")
			}
			close(right)
			return
		}
		select {
		case <-right:
		case <-r.Context().Done():
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(body)
	}))
	defer server.Close()
	runConcurrentFeature(t, server.URL, `When I send concurrent HTTP requests
  """yaml
  - name: left
    target: POST /left
    headers: {X-Side: left}
    file: left.json
    timeout: 3s
  - name: right
    target: POST /right
    headers: {X-Side: right}
    json: {side: right}
  """
Then responses retain declaration order
And the HTTP response status for "left" should be 201
And the HTTP response status should be 409
And responses retain declaration order
And the concurrent HTTP responses should have statuses "409,201"
When I select the HTTP response for "left"
Then the HTTP response field "$.side" should equal "left"
And the HTTP response header "X-Side" should equal "left"
When I select the concurrent HTTP response with status 409
Then the HTTP response field "$.side" should equal "right"
And the HTTP response header "X-Side" should equal "right"`, "")
	if calls.Load() != 2 {
		t.Error("expected one send per member")
	}
}

func TestConcurrentCases(t *testing.T) {
	var cases []struct {
		Case, Statuses, Error string
		Requests              json.RawMessage
		Calls, Select         int
	}
	data, err := os.ReadFile("../spec/http-concurrency.json")
	if err != nil || json.Unmarshal(data, &cases) != nil || len(cases) == 0 {
		t.Fatal("invalid portable cases")
	}
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		switch r.URL.Path {
		case "/ok":
			w.WriteHeader(http.StatusOK)
		case "/conflict":
			w.WriteHeader(http.StatusConflict)
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusFound)
		default:
			t.Error("unexpected target")
		}
	}))
	defer server.Close()
	for _, tc := range cases {
		t.Run(tc.Case, func(t *testing.T) {
			count.Store(0)
			steps := fmt.Sprintf("When I send concurrent HTTP requests\n  \"\"\"json\n  %s\n  \"\"\"\n", tc.Requests)
			if tc.Statuses != "" {
				steps += fmt.Sprintf("Then the concurrent HTTP responses should have statuses %q\n", tc.Statuses)
			}
			if tc.Select != 0 {
				steps += fmt.Sprintf("When I select the concurrent HTTP response with status %d\nThen the HTTP response status should be %d", tc.Select, tc.Select)
			}
			runConcurrentFeature(t, server.URL, steps, tc.Error)
			if int(count.Load()) != tc.Calls {
				t.Errorf("got %d calls, expected %d", count.Load(), tc.Calls)
			}
		})
	}
	const group = `When I send concurrent HTTP requests
  """yaml
  - {name: a, target: GET /ok}
  - {name: b, target: GET /ok}
  """`
	count.Store(0)
	runConcurrentFeature(t, server.URL, "Given I name the next HTTP request \"user\"\n"+group, "pending name")
	runConcurrentFeature(t, server.URL, "Given I remove the HTTP request header \"X-Private\"\n"+group, "pending name")
	runConcurrentFeature(t, server.URL, "When I send concurrent HTTP requests", "JSON or YAML")
	runConcurrentFeature(t, server.URL, `Then the concurrent HTTP responses should have statuses "200,200"`, "no completed")
	if count.Load() != 0 {
		t.Fatal("invalid group sent a request")
	}
	runConcurrentFeature(t, server.URL, "Given I name the next HTTP request \"a\"\nWhen I send an HTTP request to \"GET /ok\"\n"+group, "duplicate request name")
	if count.Load() != 1 {
		t.Error("group replaced an existing named response")
	}
}

type groupRoundTrip func(*http.Request) (*http.Response, error)

func (f groupRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestConcurrentWorkerCleanup(t *testing.T) {
	for _, mode := range []string{"request timeout", "caller cancellation", "failure"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				parent, cancel := context.WithCancel(t.Context())
				defer cancel()
				var group []groupRequest
				for i, timeout := range []time.Duration{time.Second, 10 * time.Second, 10 * time.Second} {
					req, err := http.NewRequestWithContext(parent, http.MethodGet, fmt.Sprintf("http://example.test/%d", i), nil)
					if err != nil {
						t.Fatal(err)
					}
					group = append(group, groupRequest{req: req, target: target{timeout: timeout}})
				}
				var gate sync.WaitGroup
				gate.Add(len(group))
				var finished atomic.Int32
				start := time.Now()
				transport := groupRoundTrip(func(req *http.Request) (*http.Response, error) {
					defer finished.Add(1)
					gate.Done()
					gate.Wait()
					if req.URL.Path == "/0" {
						switch mode {
						case "failure":
							return nil, errors.New("private-marker")
						case "caller cancellation":
							cancel()
						}
					}
					<-req.Context().Done()
					return nil, req.Context().Err()
				})
				results, err := exchangeGroup(parent, group, transport)
				if err == nil || strings.Contains(err.Error(), "private-marker") || results != nil || int(finished.Load()) != len(group) {
					t.Fatal("expected a redacted error and no outstanding workers or partial results")
				}
				switch mode {
				case "request timeout":
					if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Second {
						t.Fatalf("wrong deadline: %v", err)
					}
				case "caller cancellation":
					if !errors.Is(err, context.Canceled) {
						t.Fatalf("lost cancellation: %v", err)
					}
				case "failure":
					if !strings.Contains(err.Error(), "request 1") || time.Since(start) != 0 {
						t.Fatalf("wrong failure: %v", err)
					}
				}
			})
		})
	}
}

func TestConcurrentCancelledAtBarrier(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	pipe, writer := io.Pipe()
	defer func() { _ = pipe.Close() }()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://example.test/", pipe)
	if err != nil {
		t.Fatal(err)
	}
	gate := &groupTransport{ready: make(chan struct{})}
	gate.remaining.Store(2)
	cancel()
	if _, err := gate.RoundTrip(req); !errors.Is(err, context.Canceled) {
		t.Fatal("expected cancellation while waiting for peer")
	}
	_ = writer.Close()
	if _, err := pipe.Read(make([]byte, 1)); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("request body left open at barrier")
	}
}
