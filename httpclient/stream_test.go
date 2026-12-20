package httpclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

func runStreamFeature(t *testing.T, ctx context.Context, address, steps, want string) {
	t.Helper()
	suite := stepport.New()
	suite.Use(New())
	feature := "Feature: Delivery\nScenario: Stream\n" + strings.ReplaceAll(steps, "<base>", address)
	var out bytes.Buffer
	runner := godog.TestSuite{
		ScenarioInitializer: suite.Register,
		Options: &godog.Options{
			FeatureContents: []godog.Feature{{Name: "stream.feature", Contents: []byte(feature)}},
			DefaultContext:  ctx, Strict: true, Concurrency: 1, Format: "progress", NoColors: true, Output: &out,
		},
	}
	code := runner.Run()
	if strings.Contains(out.String(), "private-marker") {
		t.Fatal("stream data leaked")
	}
	if (code == 0) != (want == "") || !strings.Contains(out.String(), want) {
		t.Fatalf("expected %q, got status %d: %s", want, code, out.String())
	}
}

func TestStreamGate(t *testing.T) {
	gate := make(chan struct{})
	var subscriptions, audits, releases atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/release" {
			if r.Header.Get("Last-Event-ID") != "" || r.Header.Get("X-Action") != "release" || releases.Add(1) != 1 {
				t.Error("unexpected release or pending headers")
				w.WriteHeader(400)
				return
			}
			close(gate)
			w.WriteHeader(204)
			return
		}
		if r.URL.Path == "/audit" && r.Method == http.MethodGet && audits.Add(1) == 1 {
			w.Header().Set("Content-Type", "text/event-stream")
			writeResponse(t, w, "id: x\nevent: audit\ndata: {\"label\":\"checked\"}\n\n")
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != "/events" || r.Header.Get("Last-Event-ID") != "previous" || subscriptions.Add(1) != 1 {
			t.Error("unexpected subscription")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Trailer", "X-Count")
		writeResponse(t, w, ": heartbeat\n\nid: 1\nevent: update\ndata: {\"label\":\ndata: \"caf\xc3")
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
		writeResponse(t, w, "\xa9\"}\n\n")
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
		select {
		case <-gate:
			writeResponse(t, w, "id: 2\ndata: {}\n\nid: 3\ndata: {}\n\ndata: incomplete")
			w.Header().Set("X-Count", "3")
		case <-r.Context().Done():
			t.Error("subscription closed before release")
		}
	}))
	defer server.Close()
	runStreamFeature(t, t.Context(), server.URL, `Given I set the HTTP request headers
  | name          | value    |
  | Last-Event-ID | previous |
When I open HTTP stream "s" to "GET <base>/events"
  | name    | value |
  | format  | sse   |
  | first   | 2s    |
  | idle    | 2s    |
  | total   | 4s    |
  | records | 3     |
Then HTTP stream "s" header "Content-Type" should equal "text/event-stream; charset=utf-8"
When I read the next SSE event from HTTP stream "s"
Then HTTP stream "s" event type should equal "update"
And HTTP stream "s" event ID should equal "1"
And HTTP stream "s" field "$.label" should equal "café"
When I open HTTP stream "a" to "GET <base>/audit"
  | name   | value |
  | format | sse   |
And I read the next SSE event from HTTP stream "a"
Then HTTP stream "a" event ID should equal "x"
When I set the HTTP request headers
  | name     | value   |
  | X-Action | release |
Then HTTP stream "s" event ID should equal "1"
And HTTP stream "s" event type should equal "update"
And HTTP stream "s" field "$.label" should equal "café"
When I send an HTTP request to "PUT <base>/release"
Then the HTTP response status should be 204
And HTTP stream "s" event ID should equal "1"
And HTTP stream "s" should deliver event "message" with ID "2"
And HTTP stream "s" event ID should equal "2"
And HTTP stream "a" event type should equal "audit"
And HTTP stream "a" field "$.label" should equal "checked"
And HTTP stream "a" should end after 1 records
When I read the next SSE event from HTTP stream "s"
Then HTTP stream "s" event ID should equal "3"
And HTTP stream "s" should end after 3 records
And HTTP stream "s" trailer "x-count" should equal "3"
And the HTTP response status should be 204`, "")
	if subscriptions.Load() != 1 || audits.Load() != 1 || releases.Load() != 1 {
		t.Error("expected exactly one GET per stream and one release")
	}
}

const openNDJSON = `When I open HTTP stream "rows" to "GET <base>/rows"
  | name   | value  |
  | format | ndjson |
`
const readRecord = "And I read the next NDJSON record from HTTP stream \"rows\"\n"

func TestStreamClose(t *testing.T) {
	const wrongID = `When I open HTTP stream "s" to "GET <base>/events"
  | name   | value |
  | format | sse   |
And I read the next SSE event from HTTP stream "s"
Then HTTP stream "s" event ID should equal "expected"`
	for _, tc := range []struct{ name, steps, want string }{
		{"cancel", openNDJSON + readRecord + `And I cancel HTTP stream "rows"`, ""},
		{"after scenario", openNDJSON + readRecord, ""},
		{"step failed", openNDJSON + readRecord + `Then HTTP stream "rows" field "$.token" should equal "foo"`, "record 1 field $.token: value mismatch"},
		{"event ID failed", wrongID, "record 1: event ID mismatch"},
		{"stalled body", openNDJSON + "  | first | 200ms |\n" + readRecord, "deadline exceeded"},
		{"caller cancellation", openNDJSON + readRecord, "context canceled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			stopped := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(stopped)
				w.Header().Set("Content-Type", "application/x-ndjson")
				if r.URL.Path == "/events" {
					w.Header().Set("Content-Type", "text/event-stream")
					writeResponse(t, w, "id: private-marker\ndata: {}\n\n")
				} else if tc.name != "stalled body" && tc.name != "caller cancellation" {
					writeResponse(t, w, "{\"token\":\"private-marker\"}\n")
				}
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Error(err)
				}
				if tc.name == "caller cancellation" {
					cancel()
				}
				select {
				case <-r.Context().Done():
				case <-time.After(3 * time.Second):
					t.Error("client leaked a subscription")
				}
			}))
			defer server.Close()
			runStreamFeature(t, ctx, server.URL, tc.steps, tc.want)
			select {
			case <-stopped:
			case <-time.After(2 * time.Second):
				t.Fatal("server did not observe cancellation")
			}
		})
	}
}

func TestStreamFailures(t *testing.T) {
	const openSSE = `When I open HTTP stream "s" to "GET <base>/events"
  | name   | value |
  | format | sse   |
Then HTTP stream "s" should deliver event "message" with ID "1"
And HTTP stream "s" should deliver event "message" with ID "2"`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/events", "/reordered":
			next := "1"
			if r.URL.Path == "/reordered" {
				next = "3"
			}
			w.Header().Set("Content-Type", "text/event-stream")
			writeResponse(t, w, "id: 1\ndata: {}\n\nid: "+next+"\ndata: {}\n\n")
		case "/redirect":
			http.Redirect(w, r, "/rows", http.StatusFound)
		case "/rows":
			w.Header().Set("Content-Type", "application/x-ndjson")
			writeResponse(t, w, "{\"token\":\"private-marker\"}\n{}")
		case "/cut":
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.Header().Set("Content-Length", "100")
			writeResponse(t, w, "{}\n{\"token\":\"private-marker\"")
		default:
			t.Error("unexpected path")
		}
	}))
	defer server.Close()
	const finish = `Then HTTP stream "rows" should end after 2 records
`
	const trailer = `And HTTP stream "rows" trailer "X-Count" should equal "2"`
	for _, tc := range []struct{ name, steps, want string }{
		{"duplicate ID", openSSE, "record 2: event type or ID mismatch"},
		{"out of order", strings.Replace(openSSE, "/events", "/reordered", 1), "record 2: event type or ID mismatch"},
		{"wrong reader", openNDJSON + `When I read the next SSE event from HTTP stream "rows"`, "expected an SSE stream"},
		{"wrong metadata", openNDJSON + readRecord + `Then HTTP stream "rows" event type should equal "message"`, "expected an SSE stream"},
		{"unknown event", `Then HTTP stream "other" event ID should equal "1"`, "unknown HTTP stream"},
		{"incomplete reply", strings.Replace(openNDJSON, "/rows", "/cut", 1) + readRecord + readRecord, "record 2: interrupted stream"},
		{"redirect", strings.Replace(openNDJSON, "/rows", "/redirect", 1), "got status 302"},
		{"wrong method", strings.Replace(openNDJSON, "GET", "POST", 1), "expected a GET target"},
		{"wrong format", strings.Replace(openNDJSON, "ndjson", "sse", 1), "expected HTTP 200 with sse media type"},
		{"records", openNDJSON + " | records | 1 |\n" + readRecord + readRecord, "record limit exceeded"},
		{"unexpected EOF", openNDJSON + readRecord + readRecord + readRecord, "unexpected end of stream"},
		{"extra", openNDJSON + readRecord + strings.Replace(finish, "2", "1", 1), "expected end of stream"},
		{"missing trailer", openNDJSON + readRecord + readRecord + finish + trailer, "trailer \"X-Count\""},
		{"trailer before EOF", openNDJSON + readRecord + trailer, "require successful completion"},
		{"name reused", openNDJSON + openNDJSON, "unique HTTP stream name"},
		{"closed", openNDJSON + "And I cancel HTTP stream \"rows\"\n" + readRecord, "stream is closed"},
		{"unknown", readRecord, "unknown HTTP stream"},
		{"invalid duration", openNDJSON + " | first | 0s |", "positive HTTP stream duration"},
		{"invalid limit", openNDJSON + " | bytes | 0 |", "bytes between"},
		{"unknown option", openNDJSON + " | timeout | 1s |", "unknown HTTP stream option"},
		{"duplicate option", openNDJSON + " | format | sse |", "duplicate HTTP stream option"},
	} {
		t.Run(tc.name, func(t *testing.T) { runStreamFeature(t, t.Context(), server.URL, tc.steps, tc.want) })
	}
}

func TestStreamDeadlines(t *testing.T) {
	for _, tc := range []struct {
		mode                     string
		total, first, idle, want time.Duration
	}{
		{"first", time.Second, 20 * time.Millisecond, time.Second, 20 * time.Millisecond},
		{"idle", time.Second, time.Second, 30 * time.Millisecond, 40 * time.Millisecond},
		{"total", 25 * time.Millisecond, time.Second, time.Second, 25 * time.Millisecond},
		{"read context", time.Second, time.Second, time.Second, 25 * time.Millisecond},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				started := time.Now()
				ctx, cancel := context.WithTimeout(t.Context(), tc.total)
				defer cancel()
				active, stop := context.WithCancel(ctx)
				defer stop()
				req, err := http.NewRequestWithContext(active, http.MethodGet, "http://example.test/", nil)
				if err != nil {
					t.Fatal(err)
				}
				limits := streamLimits{format: "sse", total: tc.total, first: tc.first, idle: tc.idle, bytes: 4096, recordBytes: 1024, records: 4}
				sent := false
				body := scriptedRead(func(p []byte) (int, error) {
					select {
					case <-active.Done():
						return 0, fmt.Errorf("private-marker: %w", io.EOF)
					case <-time.After(10 * time.Millisecond):
						if !sent && tc.mode != "first" {
							sent = true
							return copy(p, "data: {}\n\n"), nil
						}
						return copy(p, ": heartbeat\n\n"), nil
					}
				})
				s := responseStream{
					res: &http.Response{Request: req}, interrupt: stop, stop: stop, limits: limits,
					reader: newRecordReader(body, limits), timer: time.AfterFunc(tc.first, stop),
				}
				if tc.mode != "first" {
					if err := s.next(t.Context(), false); err != nil {
						t.Fatal(err)
					}
				}
				step := t.Context()
				if tc.mode == "read context" {
					var stopStep context.CancelFunc
					step, stopStep = context.WithTimeout(step, 15*time.Millisecond)
					defer stopStep()
				}
				err = s.next(step, false)
				if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) != tc.want || s.reader != nil || s.stop != nil {
					t.Fatalf("deadline after %s, got %s: %v", tc.want, time.Since(started), err)
				}
			})
		})
	}
}

func TestStreamRecordBoundary(t *testing.T) {
	for _, end := range []bool{false, true} {
		t.Run(fmt.Sprintf("end=%t", end), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				active, cancel := context.WithCancel(t.Context())
				defer cancel()
				req, err := http.NewRequestWithContext(active, "GET", "http://example.test/", nil)
				if err != nil {
					t.Fatal(err)
				}
				limits := streamLimits{format: "ndjson", idle: time.Second, bytes: 128, recordBytes: 64, records: 1}
				reads := 0
				body := scriptedRead(func(p []byte) (int, error) {
					reads++
					if reads == 1 {
						return copy(p, "{}\n"), nil
					}
					if !end {
						t.Error("read beyond the permitted record count")
					}
					return 0, io.EOF
				})
				s := responseStream{
					res: &http.Response{Request: req}, interrupt: cancel, stop: cancel, limits: limits,
					reader: newRecordReader(body, limits), timer: time.AfterFunc(time.Second, cancel),
				}
				defer s.close()
				step, finish := context.WithCancel(t.Context())
				err = s.next(step, false)
				finish()
				synctest.Wait()
				if err != nil || active.Err() != nil {
					t.Fatalf("successful read did not detach the step context: %v", err)
				}
				err = s.next(t.Context(), end)
				if end {
					if err != nil || !s.finished || reads != 2 {
						t.Fatalf("missing EOF probe after the last permitted record: %v", err)
					}
				} else if err == nil || !strings.Contains(err.Error(), "record 2: record limit exceeded") || reads != 1 {
					t.Fatalf("expected count rejection before another read, got %v", err)
				}
				if s.stop != nil || active.Err() == nil {
					t.Error("stream still active")
				}
			})
		})
	}
}
