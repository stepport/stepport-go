package httpmock

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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

// The journal keeps its history between reads and is replaced per scenario.
type journalRead func(context.Context) ([]recordedRequest, error)

func (read journalRead) calls(ctx context.Context) ([]recordedRequest, error) { return read(ctx) }
func (journalRead) remove(context.Context) error {
	return errors.New("unexpected removal during inspection")
}
func (journalRead) Name() string { return "httpmock" }

func (read journalRead) Register(r *stepport.Registry) error {
	r.Before(func(ctx context.Context) (context.Context, error) {
		sc, _ := stepport.FromContext(ctx)
		return context.WithValue(ctx, activeKey{}, activeMocks{"notify": read}), sc.Set("window", "120ms")
	})
	registerChecks(r)
	return nil
}

func runWaitStep(t *testing.T, ctx context.Context, read journalRead, step, want string) {
	t.Helper()
	s := stepport.New()
	s.Use(read)
	feature := "Feature: notification\n  Scenario: observe\n    Then the HTTP mock \"notify\" " + step + "\n"
	var report bytes.Buffer
	code := godog.TestSuite{
		ScenarioInitializer: s.Register,
		Options: &godog.Options{
			DefaultContext: ctx, Format: "progress", Output: &report, Strict: true, NoColors: true,
			FeatureContents: []godog.Feature{{Name: "wait.feature", Contents: []byte(feature)}},
		},
	}.Run()
	if got := report.String(); (code == 0) != (want == "") || !strings.Contains(got, want) || strings.Contains(got, "PRIVATE") {
		t.Fatalf("exit %d, expected %q, got %s", code, want, got)
	}
}

func TestWaitSteps(t *testing.T) {
	t.Setenv("BAD_WAIT", "PRIVATE")
	const positive = `should receive a call within "${window}"`
	const negative = `should receive no calls for "${window}"`
	for _, tc := range []struct {
		name, step string
		// Each item reports the current total or a journal failure.
		history []int
		want    string
		elapsed time.Duration
	}{
		{"already served", positive, []int{2}, "", 0},
		{"late arrival", positive, []int{0, 0, 1}, "", 100 * time.Millisecond},
		{"recovery", positive, []int{-1, 1}, "", 50 * time.Millisecond},
		{"timeout", positive, []int{0, 0, 0}, "expected at least one call, got 0", 120 * time.Millisecond},
		{"last difference", positive, []int{0, 0, -1}, "temporary journal read failure", 120 * time.Millisecond},
		{"terminal error", positive, []int{-2}, "journal disabled", 0},
		{"already forbidden", negative, []int{1}, "expected 0 calls, got 1", 0},
		{"forbidden", negative, []int{0, 1}, "expected 0 calls, got 1", 50 * time.Millisecond},
		{"last interval", negative, []int{0, 0, 0, 1}, "expected 0 calls, got 1", 120 * time.Millisecond},
		{"quiet", negative, []int{0, 0, 0, 0}, "", 120 * time.Millisecond},
		{"unproven silence", negative, []int{0, -1}, "temporary journal read failure", 50 * time.Millisecond},
		{"no retry for snapshot", `should not have been called`, []int{-1}, "temporary journal read failure", 0},
		{"invalid duration", `should receive a call within "${env.BAD_WAIT}"`, nil, "positive HTTP mock wait duration", 0},
		{"negative window", `should receive no calls for "-1s"`, nil, "positive HTTP mock wait duration", 0},
		{"zero window", `should receive no calls for "0s"`, nil, "positive HTTP mock wait duration", 0},
		{"missing variable", `should receive a call within "${missing}"`, nil, "missing field", 0},
		{"unexpected table", negative + "\n      | invalid |", nil, "unexpected argument", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				attempts := 0
				read := func(ctx context.Context) ([]recordedRequest, error) {
					if attempts >= len(tc.history) || ctx.Err() != nil {
						t.Fatalf("unexpected journal read %d", attempts+1)
					}
					value := tc.history[attempts]
					attempts++
					switch value {
					case -1:
						return nil, fmt.Errorf("%w: Bearer PRIVATE", errTransientJournal)
					case -2:
						return nil, errors.New("journal disabled")
					default:
						return make([]recordedRequest, value), nil
					}
				}
				start := time.Now()
				runWaitStep(t, t.Context(), read, tc.step, tc.want)
				if elapsed := time.Since(start); attempts != len(tc.history) || elapsed != tc.elapsed {
					t.Errorf("got %d reads in %s, expected %d in %s", attempts, elapsed, len(tc.history), tc.elapsed)
				}
			})
		})
	}
}

func TestWaitInterruptsJournal(t *testing.T) {
	for _, tc := range []struct {
		step   string
		cancel bool
	}{
		{`should receive a call within "1s"`, false},
		{`should receive no calls for "1s"`, true},
	} {
		synctest.Test(t, func(t *testing.T) {
			parent, cancel := context.WithCancel(t.Context())
			defer cancel()
			reads := 0
			read := func(ctx context.Context) ([]recordedRequest, error) {
				reads++
				if tc.cancel {
					cancel()
				}
				<-ctx.Done()
				return nil, ctx.Err()
			}
			start := time.Now()
			runWaitStep(t, parent, read, tc.step, `HTTP mock "notify":`)
			if reads != 1 || tc.cancel && time.Since(start) != 0 || !tc.cancel && time.Since(start) != time.Second {
				t.Errorf("got %d reads in %s", reads, time.Since(start))
			}
		})
	}
}

func TestWireWaitOnlyRetriesJournalReads(t *testing.T) {
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/__admin/requests?matchingStub=mine" {
			t.Errorf("unexpected operation %s %s", r.Method, r.URL)
			w.WriteHeader(400)
			return
		}
		if reads.Add(1) == 1 {
			http.Error(w, "PRIVATE", http.StatusServiceUnavailable)
			return
		}
		writeAdminResponse(t, w, `{"requests":[{"id":"11111111-1111-4111-8111-111111111111","stubMapping":{"id":"mine"}}]}`)
	}))
	defer srv.Close()
	stub := wireStub{server: wiremock(srv.URL), ids: []string{"mine"}}
	runWaitStep(t, t.Context(), stub.calls, `should receive a call within "5s"`, "")
	if got := reads.Load(); got != 2 {
		t.Errorf("journal reads = %d", got)
	}
}

func TestWireTransientJournalErrors(t *testing.T) {
	for _, tc := range []struct {
		method    string
		status    int
		transient bool
	}{
		{"GET", 502, true}, {"GET", 503, true}, {"GET", 504, true},
		{"GET", 401, false}, {"GET", 500, false},
		{"GET", 201, false}, // A complete response with invalid JSON.
		{"GET", 0, true},    // Connection lost before the status line.
		{"GET", 200, true},  // Connection lost during the response.
		{"POST", 503, false}, {"DELETE", 502, false}, {"POST", 0, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tc.status == 0 {
				panic(http.ErrAbortHandler)
			}
			if tc.status == 200 {
				w.Header().Set("Content-Length", "512")
			}
			w.WriteHeader(tc.status)
			writeAdminResponse(t, w, "PRIVATE")
		}))
		var journal any
		err := wiremock(srv.URL).admin(t.Context(), tc.method, "requests", nil, &journal)
		srv.Close()
		if err == nil || errors.Is(err, errTransientJournal) != tc.transient || strings.Contains(err.Error(), "PRIVATE") {
			t.Errorf("%s status %d, expected transient=%v, got %v", tc.method, tc.status, tc.transient, err)
		}
	}
}
