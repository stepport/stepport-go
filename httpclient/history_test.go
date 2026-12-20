package httpclient

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
)

func TestNamedStatusPreservesState(t *testing.T) {
	var cases []struct {
		Case, Name, Result string
		Saved              map[string]int
		Active             *int
		Expected           int
	}
	data, err := os.ReadFile("../spec/http-results.json")
	if err != nil || json.Unmarshal(data, &cases) != nil || len(cases) == 0 {
		t.Fatal("invalid named status cases")
	}
	for _, tc := range cases {
		t.Run(tc.Case, func(t *testing.T) {
			s := &state{}
			for name, code := range tc.Saved {
				s.record(name, "GET", "", response{status: code})
			}
			s.last = response{}
			if tc.Active != nil {
				s.last = response{status: *tc.Active, body: []byte("active")}
			}
			s.requestName = "next"
			s.pending.headers = map[string]string{"X-Trace": "pending"}
			trial := &attempt{}
			s.attempt = trial
			ctx := context.WithValue(t.Context(), stateKey{}, s)
			before := History(ctx)
			err := namedStatus(ctx, stepport.Arguments{Values: []string{tc.Name, strconv.Itoa(tc.Expected)}})
			if (err == nil) != (tc.Result == "pass") || err != nil && string(diagnostic.From(err).Category) != tc.Result {
				t.Fatalf("expected %s, got %v", tc.Result, err)
			}
			if !slices.Equal(before, History(ctx)) || s.requestName != "next" || s.pending.headers["X-Trace"] != "pending" || s.attempt != trial {
				t.Fatal("named check changed history, pending options or attempt")
			}
			if tc.Active == nil && s.last.status != 0 || tc.Active != nil && (s.last.status != *tc.Active || string(s.last.body) != "active") {
				t.Fatal("named check changed the active response")
			}
			for name, code := range tc.Saved {
				if s.named[name].status != code {
					t.Fatal("named response changed")
				}
			}
		})
	}
}

func TestHistoryAndSelection(t *testing.T) {
	s := &state{}
	ctx := context.WithValue(t.Context(), stateKey{}, s)
	name := stepport.Arguments{Values: []string{"create"}}
	if err := nameRequest(ctx, name); err != nil {
		t.Fatal(err)
	}
	if err := nameRequest(ctx, stepport.Arguments{Values: []string{"other"}}); err == nil || s.requestName != "create" {
		t.Error("replaced a pending request name")
	}
	if err := selectResponse(ctx, name); err == nil {
		t.Error("selected a pending request")
	}
	s.record(s.requestName, "POST", "new-payment", response{
		status: 201, elapsed: 3 * time.Millisecond,
		header: http.Header{"Location": {"/payments/1"}}, body: []byte("created"),
	})
	s.requestName = ""
	if err := nameRequest(ctx, name); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("duplicate name: %v", err)
	}
	s.record("", "GET", "", response{status: 404, elapsed: time.Second})
	if s.last.status != 404 {
		t.Fatal("new request did not activate its response")
	}
	if err := selectResponse(ctx, name); err != nil {
		t.Fatal(err)
	}
	if s.last.status != 201 || string(s.last.body) != "created" || s.last.header.Get("Location") != "/payments/1" || s.last.elapsed != 3*time.Millisecond {
		t.Error("named response lost data")
	}
	want := []Exchange{
		{Name: "create", Method: "POST", Endpoint: "new-payment", Status: 201, Elapsed: 3 * time.Millisecond},
		{Method: "GET", Status: 404, Elapsed: time.Second},
	}
	snapshot := History(ctx)
	if !slices.Equal(snapshot, want) {
		t.Fatalf("unexpected history: %+v", snapshot)
	}
	snapshot[0].Status = 500
	if !slices.Equal(History(ctx), want) {
		t.Error("snapshot changed the scenario history")
	}
	other := context.WithValue(t.Context(), stateKey{}, &state{})
	if History(t.Context()) != nil || len(History(other)) != 0 || selectResponse(other, name) == nil || nameRequest(other, name) != nil {
		t.Error("history leaked between scenarios")
	}
}

func TestInvalidRequestNames(t *testing.T) {
	ctx := context.WithValue(t.Context(), stateKey{}, &state{})
	for _, name := range []string{"", "  ", " id", "id "} {
		if err := nameRequest(ctx, stepport.Arguments{Values: []string{name}}); err == nil {
			t.Errorf("accepted invalid name %q", name)
		}
	}
}

func TestElapsedBoundary(t *testing.T) {
	s := &state{}
	ctx := context.WithValue(t.Context(), stateKey{}, s)
	check := func(limit string) error {
		return checkElapsed(ctx, stepport.Arguments{Values: []string{limit}})
	}
	if err := check("3ms"); err == nil || !strings.Contains(err.Error(), "no HTTP response") {
		t.Errorf("missing response: %v", err)
	}
	s.last = response{status: 204, elapsed: 3 * time.Millisecond}
	for _, limit := range []string{"3ms", "3001us"} {
		if err := check(limit); err != nil {
			t.Errorf("within %s: %v", limit, err)
		}
	}
	if err := check("2999us"); err == nil || !strings.Contains(err.Error(), "took 3ms") {
		t.Errorf("outside threshold: %v", err)
	}
	for _, limit := range []string{"0", "-1s", "42", "bad"} {
		if err := check(limit); err == nil || !strings.Contains(err.Error(), "positive duration") {
			t.Errorf("invalid limit %q: %v", limit, err)
		}
	}
}
