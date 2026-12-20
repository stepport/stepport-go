package httpmock

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
)

// Copy this test alone to v0.5.0 to run each version's original features,
// fixtures and registered assertions against identical controlled inputs.
const (
	controlCustomer = "11111111-1111-4111-9111-111111111111"
	controlTrace    = "22222222-2222-4222-a222-222222222222"
	otherTrace      = "55555555-5555-4555-8555-555555555555"
	controlPayment  = "33333333-3333-4333-b333-333333333333"
)

type controlLookups struct{ testJournal }

func (j controlLookups) attempts(context.Context, activation) ([]recordedAttempt, []recordedAttempt, error) {
	return []recordedAttempt{
		{request: j.requests[0], status: 503, start: 1, end: 101, timed: true},
		{request: j.requests[1], status: 200, start: 102, end: 103, timed: true,
			headers: http.Header{"Content-Type": {"application/json"}}, body: []byte(`{"id":"` + controlCustomer + `"}`)},
	}, nil, nil
}

// Replace only the provider setup. The actual steps inspect controlled
// request and reply evidence and never contact shared services.
type controlMocks struct {
	bank  atomic.Int32
	mixed bool
}

func (*controlMocks) Name() string { return "httpmock" }

func (m *controlMocks) Register(r *stepport.Registry) error {
	if err := r.Config(&config{}); err != nil {
		return err
	}
	r.Before(func(ctx context.Context) (context.Context, error) {
		return context.WithValue(ctx, activeKey{}, activeMocks{}), nil
	})
	r.Step(stepport.Step{
		ID: "httpmock.enable", Pattern: "the HTTP mock {string} is enabled",
		Usage: "Replay recorded calls.", Example: `the HTTP mock "get-customer" is enabled`,
	}, func(ctx context.Context, a stepport.Arguments) error {
		active := ctx.Value(activeKey{}).(activeMocks)
		name := a.Values[0]
		switch name {
		case "authorize-payment":
			active[name] = journalRead(func(context.Context) ([]recordedRequest, error) {
				return make([]recordedRequest, m.bank.Load()), nil
			})
		case "get-customer":
			active[name] = testJournal{requests: []recordedRequest{{ID: "first"}}}
		case "customer-recovers":
			lookup := func(id string) recordedRequest {
				return recordedRequest{ID: id, Method: "GET", Path: "/customers/" + controlCustomer, Headers: http.Header{"X-Correlation-Id": {controlTrace}}}
			}
			calls := []recordedRequest{lookup("first"), lookup("second")}
			if m.mixed {
				calls[1].Headers.Set("X-Correlation-ID", otherTrace)
			}
			active[name] = controlLookups{testJournal{requests: calls}}
		default:
			return errors.New("unexpected mock in control")
		}
		return nil
	})
	registerChecks(r)
	return nil
}

func TestAuthorControls(t *testing.T) {
	for _, tc := range []struct {
		name, file, tag, defect, want, omit string
		requests                            int32
	}{
		{"health", "health", "", "", "", "", 1},
		{"health down", "health", "", "down", "$.status", "", 1},
		{"status misses down", "health", "", "down", "", `And the HTTP response body should match "health.json"`, 1},
		{"payment", "authorization", "@P01", "", "", "", 1},
		{"retrieve", "lifecycle", "@P16", "", "", "", 2},
		{"wrong ID", "lifecycle", "@P16", "id", "$.id: value mismatch", "", 2},
		{"template misses wrong ID", "lifecycle", "@P16", "id", "", `And the HTTP response field "$.id" should equal "${paymentId}"`, 2},
		{"recovery", "resilience", "@P10", "", "", "", 1},
		{"mixed correlations", "resilience", "@P10", "trace", "matching value for header", "", 1},
		{"complete stream", "streams", "@P49", "", "", "", 3},
		{"skipped event", "streams", "@P49", "skip", "stream record 2: event", "", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.tag == "" {
				t.Chdir("../examples/http")
			} else {
				t.Chdir("../acceptance")
			}
			m := &controlMocks{mixed: tc.defect == "trace"}
			var requests atomic.Int32
			gate := make(chan struct{})
			const progress = "/test/progress/" + controlCustomer
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := requests.Add(1)
				w.Header().Set("Content-Type", "application/json")
				id := controlPayment
				switch r.Method + " " + r.URL.RequestURI() {
				case "GET /health":
					if tc.defect == "down" {
						writeAdminResponse(t, w, `{"status":"DOWN"}`)
					} else {
						writeAdminResponse(t, w, `{"status":"UP"}`)
					}
					return
				case "POST /payments":
					if n != 1 || (tc.tag == "@P10" && r.Header.Get("X-Correlation-ID") != controlTrace) {
						t.Error("unexpected payment submission")
					}
					m.bank.Add(1)
					w.WriteHeader(201)
				case "GET /payments/" + controlPayment:
					if n != 2 {
						t.Error("retrieved before creation")
					}
					if tc.defect == "id" {
						id = "44444444-4444-4444-8444-444444444444"
					}
				case "POST " + progress:
					if n != 1 {
						t.Error("unexpected preparation")
					}
					w.WriteHeader(201)
					writeAdminResponse(t, w, `{"status":"PENDING"}`)
					return
				case "GET " + progress:
					if n != 2 {
						t.Error("unexpected subscription")
					}
					w.Header().Set("Content-Type", "text/event-stream")
					event := func(i int, status string) {
						writeAdminResponse(t, w, fmt.Sprintf("id: %s-%d\nevent: payment\ndata: {\"status\":%q,\"label\":\"café\"}\n\n", controlCustomer, i, status))
					}
					event(1, "PENDING")
					if err := http.NewResponseController(w).Flush(); err != nil {
						t.Error(err)
					}
					select {
					case <-r.Context().Done():
						t.Error("stream cancelled before release")
					case <-gate:
						if tc.defect != "skip" {
							event(2, "PROCESSING")
						}
						event(3, "AUTHORIZED")
					}
					return
				case "PUT " + progress:
					if n != 3 || m.bank.Add(1) != 1 {
						t.Error("unexpected release")
						return
					}
					close(gate)
					w.WriteHeader(201)
				default:
					t.Error("unexpected HTTP operation")
					http.Error(w, "unexpected operation", 400)
					return
				}
				writeAdminResponse(t, w, fmt.Sprintf(`{"id":%q,"customerId":%q,"status":"AUTHORIZED","amount":1250,"currency":"BRL"}`, id, controlCustomer))
			}))
			defer server.Close()
			for _, key := range []string{"APP_URL", "BANK_URL", "CUSTOMER_URL", "EXAMPLE_URL", "STEPPORT_HTTPCLIENT__BASEURL"} {
				t.Setenv(key, server.URL)
			}
			t.Setenv("PLAYGROUND_TOKEN", "PRIVATE")
			random := append(bytes.Repeat([]byte{0x11}, 16), bytes.Repeat([]byte{0x22}, 128)...)
			s := stepport.New(stepport.WithConfig("stepport.yaml"), stepport.WithRandom(bytes.NewReader(random)))
			s.Use(httpclient.New())
			if tc.tag != "" {
				s.Use(m)
			}
			if err := s.Validate(); err != nil {
				t.Fatal(err)
			}
			path := "features/" + tc.file + ".feature"
			feature, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if tc.omit != "" {
				if !bytes.Contains(feature, []byte(tc.omit)) {
					t.Fatal("missing control step")
				}
				feature = bytes.Replace(feature, []byte(tc.omit), nil, 1)
			}
			var report bytes.Buffer
			exit := godog.TestSuite{
				ScenarioInitializer: s.Register,
				Options: &godog.Options{Strict: true, NoColors: true, Format: "progress", Output: &report, Tags: tc.tag,
					FeatureContents: []godog.Feature{{Name: path, Contents: feature}}},
			}.Run()
			if strings.Contains(report.String(), "PRIVATE") || strings.Contains(report.String(), otherTrace) {
				t.Fatal("sensitive evidence in report")
			}
			if (exit == 0) != (tc.want == "") || !strings.Contains(report.String(), tc.want) || requests.Load() != tc.requests {
				t.Fatalf("expected %q and %d requests, got exit %d and %d requests: %s", tc.want, tc.requests, exit, requests.Load(), report.String())
			}
		})
	}
}

// P14's independent observer starts before the recorded replay response.
// Its deadline does not depend on when the assertion under test finishes.
func TestAuthorControlDuplicate(t *testing.T) {
	const paymentBody = `{"paymentId":"` + controlPayment + `"}`
	const checks = `call count over "2s" should be at least 1
    And the HTTP mock "notify" call count over "2s" should equal 1`
	feature, err := os.ReadFile("../acceptance/features/notifications.feature")
	if err != nil {
		t.Fatal(err)
	}
	p14, _, _ := strings.Cut(strings.ReplaceAll(string(feature), "\r\n", "\n"), "@P15")
	if !strings.Contains(p14, `And the HTTP mock "notify-customer" `+strings.ReplaceAll(checks, `"notify"`, `"notify-customer"`)) {
		t.Fatal("P14 observation changed")
	}
	for _, tc := range []struct {
		name               string
		duplicate, instant bool
	}{
		{"one delivery", false, false}, {"late duplicate", true, false}, {"immediate misses duplicate", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				first := recordedRequest{ID: "event-1", Body: []byte(paymentBody)}
				var journal atomic.Pointer[[]recordedRequest]
				journal.Store(&[]recordedRequest{first})
				observed := make(chan []recordedRequest, 1)
				go func() {
					time.Sleep(2 * time.Second)
					observed <- *journal.Load()
				}()
				synctest.Wait()
				replayed := time.Now()
				if tc.duplicate {
					time.AfterFunc(1800*time.Millisecond, func() {
						second := recordedRequest{ID: "event-2", Body: []byte(paymentBody)}
						journal.Store(&[]recordedRequest{first, second})
					})
				}
				read := journalRead(func(context.Context) ([]recordedRequest, error) { return *journal.Load(), nil })
				if tc.instant {
					runWaitStep(t, t.Context(), read, "should have been called once", "")
					if time.Since(replayed) != 0 {
						t.Fatal("snapshot waited")
					}
				} else {
					want := ""
					if tc.duplicate {
						want = "exactly 1, got 2"
					}
					runWaitStep(t, t.Context(), read, checks, want)
					elapsed := time.Since(replayed)
					if !tc.duplicate && elapsed != 2*time.Second || tc.duplicate && (elapsed < 1800*time.Millisecond || elapsed > 2*time.Second) {
						t.Fatalf("unexpected observation duration %s", elapsed)
					}
				}
				calls := <-observed
				if time.Since(replayed) != 2*time.Second || len(calls) == 0 || calls[0].ID != first.ID {
					t.Fatal("incomplete replay observation")
				}
				if tc.duplicate {
					if len(calls) != 2 || calls[0].ID == calls[1].ID || !bytes.Equal(calls[0].Body, calls[1].Body) {
						t.Fatal("unproven duplicate")
					}
				} else if len(calls) != 1 {
					t.Fatal("unexpected duplicate")
				}
			})
		})
	}
}
