package httpmock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

func journalServer(t *testing.T, replies ...string) wiremock {
	t.Helper()
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(reads.Add(1))
		if r.Method != "GET" || r.URL.RequestURI() != "/PRIVATE/__admin/requests" || n > len(replies) {
			t.Errorf("unexpected provider operation %s %s", r.Method, r.URL)
			w.WriteHeader(400)
			return
		}
		writeAdminResponse(t, w, replies[n-1])
	}))
	t.Cleanup(func() {
		srv.Close()
		if got := int(reads.Load()); got != len(replies) {
			t.Errorf("expected %d snapshots, got %d", len(replies), got)
		}
	})
	return wiremock(srv.URL + "/PRIVATE/")
}

func fullJournal(events ...string) string {
	return fmt.Sprintf(`{"requests":[%s],"meta":{"total":%d},"requestJournalDisabled":false}`,
		strings.Join(events, ","), len(events))
}

func TestProviderObservations(t *testing.T) {
	const first = "00000000-0000-4000-8000-000000000001"
	const second = "00000000-0000-4000-8000-000000000002"
	const foreign = "00000000-0000-4000-8000-000000000003"
	event := func(n int, mapping string) string {
		return fmt.Sprintf(`{"id":"aa000000-0000-4000-8000-00000000000%d","wasMatched":true,"stubMapping":{"id":%q}}`, n, mapping)
	}
	// The real WireMock fallback for an unmatched request also has a stub ID.
	unmatched := func(method, path string) string {
		return fmt.Sprintf(`{"id":"bb000000-0000-4000-8000-000000000001","wasMatched":false,"stubMapping":{"id":%q},
			"request":{"method":%q,"url":%q,"headers":{"Authorization":"PRIVATE"}}}`, first, method, path)
	}
	prior, valid := event(1, foreign), event(2, first)
	wrongMethod := unmatched("GET", "/authorizations")
	wrongPath := unmatched("POST", "/authorizations/v2")
	for _, tc := range []struct {
		name  string
		reads []string
		check providerCheck
		want  string
	}{
		{"only baseline", []string{fullJournal(prior), fullJournal(prior)}, silentProvider, ""},
		{"no unmatched on empty", []string{fullJournal(), fullJournal()}, matchedProvider, ""},
		{"no calls to allowed mock", []string{fullJournal(), fullJournal()}, onlyMock, "got 0"},
		{"wrong method", []string{fullJournal(), fullJournal(wrongMethod)}, silentProvider, "expected 0 requests, got 1"},
		{"wrong path", []string{fullJournal(), fullJournal(valid, wrongPath)}, matchedProvider, "expected 0 unmatched requests, got 1"},
		{"fallback stub", []string{fullJournal(), fullJournal(wrongPath)}, onlyMock, "got 1 outside the mock"},
		{"different mapping", []string{fullJournal(), fullJournal(prior)}, matchedProvider, ""},
		{"different mock", []string{fullJournal(), fullJournal(prior)}, onlyMock, "got 1 outside the mock"},
		{"all sequence mappings", []string{fullJournal(prior), fullJournal(valid, prior), fullJournal(prior, event(3, second), valid)}, onlyMock, ""},
		{"fixed baseline", []string{fullJournal(), fullJournal(valid), fullJournal(valid)}, silentProvider, "expected 0 requests, got 1"},
		{"two requests", []string{fullJournal(), fullJournal(valid, event(3, first))}, silentProvider, "expected 0 requests, got 2"},
		{"lost baseline", []string{fullJournal(prior), fullJournal()}, silentProvider, "journal unavailable"},
		{"removed after first check", []string{fullJournal(), fullJournal(valid), fullJournal(event(3, first))}, onlyMock, "journal unavailable"},
		{"changed mapping", []string{fullJournal(prior), fullJournal(event(1, first))}, matchedProvider, "journal unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := journalServer(t, tc.reads...)
			ps := map[string]provider{"bank": w}
			ctx := context.WithValue(t.Context(), observationsKey{}, make(observations))
			ctx = context.WithValue(ctx, activeKey{}, activeMocks{"pay": wireStub{server: w, ids: []string{first, second}}})
			args := stepport.Arguments{Values: []string{"bank"}}
			if err := observeProvider.step(ps)(ctx, args); err != nil {
				t.Fatal(err)
			}
			if len(tc.reads) == 3 {
				if err := matchedProvider.step(ps)(ctx, args); err != nil {
					t.Fatal(err)
				}
			}
			if tc.check == onlyMock {
				args.Values = append(args.Values, "pay")
			}
			err := tc.check.step(ps)(ctx, args)
			if (err == nil) != (tc.want == "") || err != nil &&
				(!strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), `HTTP provider "bank"`) ||
					strings.Contains(err.Error(), "PRIVATE") || strings.Contains(err.Error(), "0000-4000") || strings.Contains(err.Error(), "/authorizations")) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestProviderObservationScope(t *testing.T) {
	const start = `Given I start observing HTTP provider "customer"`
	const silent = `Then the HTTP provider "customer" should have received no requests`
	const only = `Then the HTTP provider "customer" should have served only HTTP mock "lookup"`
	for _, tc := range []struct {
		name, steps, want string
		reads             int
	}{
		{"not started", silent, "not being observed", 0},
		{"unknown", `Given I start observing HTTP provider "missing"`, "unknown HTTP provider", 0},
		{"table", start + "\n    | unexpected |", "unexpected argument", 0},
		{"inactive", start + "\n  " + only, "not enabled on HTTP provider", 1},
		{"same instance", start + "\n  " + strings.Replace(start, "customer", "alias", 1), "already being observed", 1},
		{"separate scenarios", start + "\n  " + silent + "\nScenario: next\n  " + start + "\n  " + silent, "", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var replies []string
			for range tc.reads {
				replies = append(replies, fullJournal())
			}
			w := journalServer(t, replies...)
			t.Setenv("MOCK_URL", strings.TrimSuffix(string(w), "/"))
			cfg := strings.Replace(settings, "  mocks:", "    alias: {type: wiremock, url: '${env.MOCK_URL}/'}\n  mocks:", 1)
			s := suite(t, cfg)
			feature := "Feature: isolated providers\nScenario: observe\n  " + tc.steps + "\n"
			var report bytes.Buffer
			code := godog.TestSuite{
				ScenarioInitializer: s.Register,
				Options: &godog.Options{
					Format: "progress", Output: &report, Strict: true, NoColors: true,
					FeatureContents: []godog.Feature{{Name: "provider.feature", Contents: []byte(feature)}},
				},
			}.Run()
			if (code == 0) != (tc.want == "") || !strings.Contains(report.String(), tc.want) {
				t.Fatalf("exit %d: %s", code, report.String())
			}
		})
	}
}

func TestInvalidProviderSnapshots(t *testing.T) {
	const match = `{"id":"aa000000-0000-4000-8000-000000000001","wasMatched":true}`
	const miss = `{"id":"aa000000-0000-4000-8000-000000000002","wasMatched":false}`
	for _, raw := range []string{
		`PRIVATE`, `{}`, `{"requests":[],"requestJournalDisabled":false}`,
		`{"requests":[],"meta":{"total":1},"requestJournalDisabled":false}`,
		`{"requests":[],"meta":{"total":0},"requestJournalDisabled":true}`,
		fullJournal(match), fullJournal(miss, miss), fullJournal(miss, strings.Replace(miss, "aa", "AA", 1)),
		fullJournal(`{"id":"PRIVATE","wasMatched":false}`),
		fullJournal(`{"id":"aa000000-0000-4000-8000-000000000003"}`),
		strings.Repeat(" ", (4<<20)+1-len(fullJournal())) + fullJournal(),
	} {
		w := journalServer(t, raw)
		ctx := context.WithValue(t.Context(), observationsKey{}, make(observations))
		err := observeProvider.step(map[string]provider{"bank": w})(ctx, stepport.Arguments{Values: []string{"bank"}})
		if err == nil || !strings.Contains(err.Error(), "journal unavailable") || strings.Contains(err.Error(), "PRIVATE") {
			t.Errorf("expected safe provider failure, got %v", err)
		}
	}
}

func TestProviderReadCancellationAndRedaction(t *testing.T) {
	w := journalServer(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := w.snapshot(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("expected cancellation, got %v", err)
	}
	past, stop := context.WithDeadline(t.Context(), time.Unix(1, 0))
	defer stop()
	if _, err := w.snapshot(past); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected timeout, got %v", err)
	}
	id := wireID()
	err := (wireStub{server: w, ids: []string{id}}).remove(ctx)
	if err == nil || strings.Contains(err.Error(), id) || strings.Contains(err.Error(), "PRIVATE") {
		t.Errorf("unexpected cleanup error: %v", err)
	}
}

func TestWireRecordedRequestEvidence(t *testing.T) {
	for _, raw := range []string{"", `{"method":"GET","url":"/"}`, `{"method":"GET","url":"/","headers":{}}`} {
		event := wireEvent{ID: wireID()}
		if raw != "" {
			event.Request = json.RawMessage(raw)
		}
		call, err := event.recorded()
		if err != nil || call.ID != event.ID || (call.Headers != nil) != strings.Contains(raw, "headers") {
			t.Fatalf("unexpected request identity or headers: %#v, %v", call, err)
		}
	}
}

func TestWireSequenceRejectsSharedEvent(t *testing.T) {
	id := wireID()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mapping := r.URL.Query().Get("matchingStub")
		writeAdminResponse(t, w, fullJournal(fmt.Sprintf(`{"id":%q,"wasMatched":true,"stubMapping":{"id":%q}}`, id, mapping)))
	}))
	defer srv.Close()
	stub := wireStub{server: wiremock(srv.URL), ids: []string{wireID(), wireID()}}
	if calls, err := stub.calls(t.Context()); err == nil || len(calls) != 0 || strings.Contains(err.Error(), id) {
		t.Errorf("expected a safe failure for inconsistent mappings, got %d calls and %v", len(calls), err)
	}
}
