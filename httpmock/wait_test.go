package httpmock

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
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
	const count = `call count over "${window}" should `
	const exact = count + "equal 1"
	const minimum = count + "be at least 1"
	const maximum = count + "be at most 1"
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
		{"numeric zero", "call count should equal 0", []int{0}, "", 0},
		{"numeric one", "call count should equal 1", []int{1}, "", 0},
		{"numeric multiple", "call count should equal 3", []int{3}, "", 0},
		{"numeric mismatch", "call count should equal 1", []int{2}, "expected 1 call, got 2", 0},
		{"numeric unavailable", "call count should equal 0", []int{-1}, "temporary journal read failure", 0},
		{"numeric overflow", "call count should equal 18446744073709551616", nil, "call count out of range", 0},
		{"plural zero", "should have been called 0 times", nil, "use once", 0},
		{"plural one", "should have been called 1 times", nil, "use once", 0},
		{"plural multiple", "should have been called 2 times", []int{2}, "", 0},
		{"invalid duration", `should receive a call within "${env.BAD_WAIT}"`, nil, "positive HTTP mock wait duration", 0},
		{"negative window", `should receive no calls for "-1s"`, nil, "positive HTTP mock wait duration", 0},
		{"zero window", `should receive no calls for "0s"`, nil, "positive HTTP mock wait duration", 0},
		{"missing variable", `should receive a call within "${missing}"`, nil, "missing field", 0},
		{"unexpected table", negative + "\n      | invalid |", nil, "unexpected argument", 0},
		{"exact already served", exact, []int{1, 1, 1, 1}, "", 120 * time.Millisecond},
		{"exact at boundary", exact, []int{0, 0, 0, 1}, "", 120 * time.Millisecond},
		{"no delivery", exact, []int{0, 0, 0, 0}, "exactly 1, got 0", 120 * time.Millisecond},
		{"early excess", exact, []int{2}, "exactly 1, got 2", 0},
		{"late duplicate", exact, []int{1, 1, 1, 2}, "exactly 1, got 2", 120 * time.Millisecond},
		{"exact zero", count + "equal 0", []int{0, 0, 0, 0}, "", 120 * time.Millisecond},
		{"final read failed", exact, []int{1, 1, 1, -1}, "temporary journal read failure", 120 * time.Millisecond},
		{"minimum starts satisfied", minimum, []int{2}, "", 0},
		{"minimum early success", minimum, []int{0, 1}, "", 50 * time.Millisecond},
		{"minimum on boundary", minimum, []int{0, 0, 0, 1}, "", 120 * time.Millisecond},
		{"minimum unmet", minimum, []int{0, 0, 0, 0}, "at least 1, got 0", 120 * time.Millisecond},
		{"minimum zero reads once", count + "be at least 0", []int{0}, "", 0},
		{"minimum failed read", minimum, []int{-1}, "temporary journal read failure", 0},
		{"maximum waits", maximum, []int{0, 1, 1, 1}, "", 120 * time.Millisecond},
		{"maximum exceeded", maximum, []int{1, 2}, "at most 1, got 2", 50 * time.Millisecond},
		{"maximum at boundary", count + "be at most 0", []int{0, 0, 0, 1}, "at most 0, got 1", 120 * time.Millisecond},
		{"maximum final read failed", maximum, []int{0, 0, 0, -2}, "journal disabled", 120 * time.Millisecond},
		{"zero count window", `call count over "0s" should equal 0`, nil, "positive HTTP mock wait duration", 0},
		{"count overflow", count + "equal 18446744073709551616", nil, "call count out of range", 0},
		{"count table", exact + "\n      | invalid |", nil, "unexpected argument", 0},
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
						calls := make([]recordedRequest, value)
						for i := range calls {
							calls[i].ID = fmt.Sprintf("PRIVATE-%d", i)
						}
						return calls, nil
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

func TestConsecutiveObservations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var reads []time.Duration
		read := func(context.Context) ([]recordedRequest, error) {
			elapsed := time.Since(start)
			reads = append(reads, elapsed)
			calls := []recordedRequest{{ID: "first"}}
			if elapsed >= 75*time.Millisecond {
				calls = append(calls, recordedRequest{ID: "duplicate"})
			}
			return calls, nil
		}
		// The snapshot and arrival pass. Each exact check gets a fresh
		// deadline, and only the second window can see the late duplicate.
		runWaitStep(t, t.Context(), read, `call count should equal 1
    And the HTTP mock "notify" should receive a call within "1s"
    And the HTTP mock "notify" call count over "40ms" should equal 1
    And the HTTP mock "notify" call count over "40ms" should equal 1`, "exactly 1, got 2")
		if !slices.Equal(reads, []time.Duration{0, 0, 0, 40 * time.Millisecond, 40 * time.Millisecond, 80 * time.Millisecond}) {
			t.Fatalf("unexpected journal read schedule %v", reads)
		}
	})
}

func TestWaitInterruptsJournal(t *testing.T) {
	for _, tc := range []struct {
		step   string
		cancel bool
	}{
		{`should receive a call within "1s"`, false},
		{`should receive no calls for "1s"`, true},
		{`call count over "1s" should equal 1`, true},
		{`call count over "1s" should be at least 1`, true},
		{`call count over "1s" should be at most 0`, true},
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

func TestWindowRetainsEventIdentity(t *testing.T) {
	a := recordedRequest{ID: "PRIVATE-first"}
	b := recordedRequest{ID: "PRIVATE-second"}
	for _, tc := range []struct {
		name   string
		before []recordedRequest
		after  []recordedRequest
		want   string
	}{
		{"reordered", []recordedRequest{a, b}, []recordedRequest{b, a}, ""},
		{"new event", []recordedRequest{a}, []recordedRequest{b, a}, ""},
		{"same total replaced", []recordedRequest{a}, []recordedRequest{b}, "lost an earlier event"},
		{"eviction", []recordedRequest{a, b}, []recordedRequest{b}, "lost an earlier event"},
		{"duplicate", []recordedRequest{a}, []recordedRequest{a, a}, "missing or duplicate"},
		{"missing", []recordedRequest{a}, []recordedRequest{a, {}}, "missing or duplicate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := 0
				read := func(context.Context) ([]recordedRequest, error) {
					reads++
					if reads == 1 {
						return tc.before, nil
					}
					return tc.after, nil
				}
				runWaitStep(t, t.Context(), read, `call count over "20ms" should equal 2`, tc.want)
				if reads != 2 {
					t.Errorf("expected one initial and one final read, got %d", reads)
				}
			})
		})
	}
}

func TestWindowFreshFinalRead(t *testing.T) {
	// A snapshot that started before the deadline cannot prove the final
	// count, even if it takes longer than the entire window to complete.
	for _, tc := range []struct {
		name, want string
		elapsed    time.Duration
	}{
		{"duplicate", "exactly 1, got 2", 30 * time.Millisecond},
		{"blocked", "context deadline exceeded", 5*time.Second + 20*time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				reads := 0
				read := func(ctx context.Context) ([]recordedRequest, error) {
					reads++
					if reads == 1 {
						time.Sleep(30 * time.Millisecond)
						return []recordedRequest{{ID: "first"}}, nil
					}
					if tc.name == "blocked" {
						<-ctx.Done()
						return nil, ctx.Err()
					}
					return []recordedRequest{{ID: "first"}, {ID: "late"}}, nil
				}
				runWaitStep(t, t.Context(), read, `call count over "20ms" should equal 1`, tc.want)
				if reads != 2 || time.Since(start) != tc.elapsed {
					t.Errorf("got %d reads in %s, expected 2 in %s", reads, time.Since(start), tc.elapsed)
				}
			})
		})
	}
}

func TestWindowHonorsCallerDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
		defer cancel()
		reads := 0
		read := func(context.Context) ([]recordedRequest, error) {
			reads++
			return []recordedRequest{{ID: "first"}}, nil
		}
		runWaitStep(t, ctx, read, `call count over "2s" should equal 1`, "context deadline exceeded")
		if reads != 1 || time.Since(start) != 25*time.Millisecond {
			t.Errorf("unexpected read after caller deadline: %d reads in %s", reads, time.Since(start))
		}
	})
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
	// The ID-only event is already present. A minimum can use it immediately.
	runWaitStep(t, t.Context(), stub.calls, `call count over "5s" should be at least 1`, "")
	if got := reads.Load(); got != 3 {
		t.Errorf("expected one additional journal read, got %d total", got)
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
