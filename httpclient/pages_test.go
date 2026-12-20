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
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

type observationCases struct {
	Pages []struct {
		Name, Error string
		Plan        json.RawMessage
		Pages       []struct {
			ExpectedCursor, Raw string
			Status              int
			Body                json.RawMessage
		}
	}
	LocationBase string
	Locations    []struct {
		Header string
		Want   *string
	}
	Poll []struct {
		Name, Error, RetryAfter, Duration string
		Foreign                           bool
		Reads                             []struct {
			Status     int
			State      any
			RetryAfter string
			Cancel     bool
		}
	}
}

func observationSpec(t *testing.T) observationCases {
	t.Helper()
	var spec observationCases
	b, err := os.ReadFile("../spec/http-pages.json")
	if err != nil || json.Unmarshal(b, &spec) != nil || len(spec.Pages) == 0 || len(spec.Poll) == 0 || len(spec.Locations) == 0 {
		t.Fatal("missing observation cases")
	}
	return spec
}

func runObservation(t *testing.T, ctx context.Context, base string, steps, want string, plan []byte) {
	t.Helper()
	root := t.TempDir()
	config := fmt.Sprintf(`fixtures: %q
assertions:
  wait: {interval: 5ms}
httpclient:
  baseURL: %q
  followRedirects: true
  headers: {Authorization: Bearer private-marker}
`, root, base)
	if plan != nil {
		if err := os.WriteFile(filepath.Join(root, "plan.json"), plan, 0600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "stepport.yaml")
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	suite := stepport.New(stepport.WithConfig(path))
	suite.Use(New())
	var out bytes.Buffer
	runner := godog.TestSuite{ScenarioInitializer: suite.Register, Options: &godog.Options{
		DefaultContext: ctx, Strict: true, Concurrency: 1, Format: "progress", NoColors: true, Output: &out,
		FeatureContents: []godog.Feature{{Name: "read.feature", Contents: []byte("Feature: Read\nScenario: Observe\n" + steps)}},
	}}
	code := runner.Run()
	if strings.Contains(out.String(), "private-marker") || strings.Contains(out.String(), base) {
		t.Fatal("observation disclosed private data")
	}
	if (code == 0) != (want == "") || !strings.Contains(out.String(), want) {
		t.Fatalf("wanted %q, got %d: %s", want, code, &out)
	}
}

func rejectForeign(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("foreign host received a request") }))
	t.Cleanup(srv.Close)
	return srv.URL + "/private-marker"
}

func TestHTTPPages(t *testing.T) {
	foreign := rejectForeign(t)
	for _, tc := range observationSpec(t).Pages {
		t.Run(tc.Name, func(t *testing.T) {
			var calls atomic.Int32
			var plan struct{ Cursor string }
			if err := json.Unmarshal(tc.Plan, &plan); err != nil {
				t.Fatal(err)
			}
			if plan.Cursor == "" {
				plan.Cursor = "cursor"
			}
			svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := int(calls.Add(1))
				if n > len(tc.Pages) {
					t.Error("unexpected page request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				page := tc.Pages[n-1]
				query := r.URL.Query()
				if r.Method != "GET" || r.URL.Path != "/payments" || r.Header.Get("Authorization") != "Bearer private-marker" ||
					query.Get(plan.Cursor) != page.ExpectedCursor || query.Has(plan.Cursor) != (n > 1) || query.Get("limit") != "1" ||
					!slices.Equal(query["status"], []string{"a", "b"}) {
					t.Error("pagination changed the request")
				}
				w.Header().Set("Content-Type", "application/json")
				switch {
				case page.Status != 0:
					w.Header().Set("Location", foreign)
					w.WriteHeader(page.Status)
				case page.Raw != "":
					_, _ = io.WriteString(w, page.Raw)
				default:
					_, _ = w.Write(page.Body)
				}
			}))
			defer svc.Close()
			runObservation(t, t.Context(), svc.URL, `Then I check HTTP pages from "GET /payments?limit=1&status=a&status=b" against "plan.json" within "2s"`, tc.Error, tc.Plan)
			if int(calls.Load()) != len(tc.Pages) {
				t.Error("unexpected page count")
			}
		})
	}
}

func TestPageReadAndNamedStatus(t *testing.T) {
	var calls atomic.Int32
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case n == 1 && r.Method == "POST" && r.URL.Path == "/payments":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"a"}`)
		case n == 2 && r.Method == "GET" && r.URL.Path == "/payments":
			_, _ = io.WriteString(w, `{"items":[{"id":"a"}],"nextCursor":""}`)
		case n == 3 && r.Method == "GET" && r.URL.Path == "/next" && r.Header.Get("X-Next") == "yes":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Error("unexpected request or lost pending header")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer svc.Close()
	runObservation(t, t.Context(), svc.URL, `Given I name the next HTTP request "creation"
When I send an HTTP request to "POST /payments"
Then I check HTTP pages from "GET /payments" against "plan.json" within "2s"
Given I name the next HTTP request "next"
And I set the HTTP request headers
  | name   | value |
  | X-Next | yes   |
Then the HTTP response status for "creation" should be 201
And the HTTP response status should be 201
When I send an HTTP request to "GET /next"
Then the HTTP response status for "next" should be 204
And the HTTP response status for "creation" should be 201
And the HTTP response status should be 204`, "", []byte(`{"ids":["a"],"pageCount":1}`))
	if calls.Load() != 3 {
		t.Fatalf("expected three requests, got %d", calls.Load())
	}
}

func TestHTTPPageCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var calls atomic.Int32
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		cancel()
		<-r.Context().Done()
	}))
	defer svc.Close()
	plan := []byte(`{"ids":["a"],"pageCount":1}`)
	runObservation(t, t.Context(), svc.URL, `Then I check HTTP pages from "POST /payments" against "plan.json" within "2s"`, "GET target", plan)
	runObservation(t, t.Context(), svc.URL, `Then I check HTTP pages from "GET /payments?cursor=old" against "plan.json" within "2s"`, "without a cursor", plan)
	runObservation(t, ctx, svc.URL, `Then I check HTTP pages from "GET /payments" against "plan.json" within "2s"`, "context canceled", plan)
	if calls.Load() != 1 {
		t.Error("unexpected cancelled request count")
	}
}

func TestHTTPPoll(t *testing.T) {
	foreign := rejectForeign(t)
	for _, tc := range observationSpec(t).Poll {
		t.Run(tc.Name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var posts, reads atomic.Int32
			svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer private-marker" {
					t.Error("missing configured credential")
				}
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/v1/submit" && r.Method == "POST" {
					posts.Add(1)
					location := "status?key=private-marker"
					if tc.Foreign {
						location = foreign
					}
					if tc.RetryAfter != "" {
						w.Header().Set("Retry-After", tc.RetryAfter)
					}
					w.Header().Set("Location", location)
					w.WriteHeader(http.StatusAccepted)
					return
				}
				if r.URL.Path != "/v1/status" || r.Method != "GET" || r.URL.Query().Get("key") != "private-marker" ||
					r.Header.Get("X-Submit") != "" {
					t.Error("unsafe status request")
				}
				n := int(reads.Add(1))
				if n > len(tc.Reads) {
					t.Error("unexpected extra poll")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				step := tc.Reads[n-1]
				if step.Cancel {
					cancel()
					<-r.Context().Done()
					return
				}
				if step.RetryAfter != "" {
					w.Header().Set("Retry-After", step.RetryAfter)
				}
				if step.Status != 0 {
					w.Header().Set("Location", foreign)
					w.WriteHeader(step.Status)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"status": step.State, "key": "private-marker"})
			}))
			defer svc.Close()
			timeout := tc.Duration
			if timeout == "" {
				timeout = "2s"
			}
			steps := `Given I name the next HTTP request "submit"
And I set the HTTP request headers
  | name | value |
  | X-Submit | once |
When I send an HTTP request to "POST /v1/submit"
Then I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "` + timeout + `"`
			if tc.Error == "" {
				steps += `
And the HTTP response status for "submit" should be 202
And the HTTP response status should be 200
And the HTTP response field "$.status" should equal "COMPLETED"
When I select the HTTP response for "submit"
Then the HTTP response status should be 202`
			}
			runObservation(t, ctx, svc.URL, steps, tc.Error, nil)
			if posts.Load() != 1 || int(reads.Load()) != len(tc.Reads) {
				t.Errorf("expected one POST and %d status reads, got %d and %d", len(tc.Reads), posts.Load(), reads.Load())
			}
		})
	}
}

func TestHTTPStatusAddress(t *testing.T) {
	spec := observationSpec(t)
	for _, tc := range spec.Locations {
		last := response{status: 202, address: spec.LocationBase, header: http.Header{"Location": {tc.Header}}}
		got, err := statusAddress(last)
		if tc.Want == nil && err == nil || tc.Want != nil && (err != nil || got != *tc.Want) {
			t.Errorf("wrong Location result for %q", tc.Header)
		}
	}
	for _, last := range []response{{}, {status: 202}, {status: 202, header: http.Header{"Location": {"/a", "/b"}}, address: spec.LocationBase}} {
		if _, err := statusAddress(last); err == nil {
			t.Error("accepted missing or ambiguous Location")
		}
	}
}

func TestHTTPRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		want := now.Add(3 * time.Second)
		for _, raw := range []string{"3", want.UTC().Format(http.TimeFormat)} {
			next, err := retryTime(http.Header{"Retry-After": {raw}}, now)
			if err != nil || !next.Equal(want) {
				t.Errorf("wrong next read for %q", raw)
			}
		}
		for _, values := range [][]string{{"-1"}, {"1", "2"}, {"0.5"}, {"999999999999999999999"}} {
			if _, err := retryTime(http.Header{"Retry-After": values}, now); err == nil {
				t.Error("invalid Retry-After")
			}
		}
		ctx, stop := context.WithTimeout(t.Context(), time.Second)
		defer stop()
		if err := waitForStatusRead(ctx, want); err != context.DeadlineExceeded || time.Since(now) != time.Second {
			t.Error("Retry-After overran the caller's budget")
		}
		if err := waitForStatusRead(t.Context(), want); err != nil || !time.Now().Equal(want) {
			t.Error("read permitted before the server's Retry-After")
		}
	})
}
