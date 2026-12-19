package httpmock

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func attemptFixture() (wireStub, wireEvent) {
	stub := wireStub{
		ids: []string{"last", "middle", "first"}, scenario: "retry",
		sizes: map[string]int{"first": 2, "middle": 2, "last": 2},
	}
	matched := true
	event := wireEvent{
		ID: wireID(), WasMatched: &matched,
		Request:  json.RawMessage(`{"loggedDate":10,"method":"GET","url":"/lookup","headers":{"X-Trace":"one"}}`),
		Timing:   json.RawMessage(`{"addedDelay":2,"totalTime":3}`),
		Response: json.RawMessage(`{"status":503,"headers":{"X-Result":"retry","x-tags":["a","b"]},"bodyAsBase64":"b2s=","body":"wrong"}`),
	}
	event.StubMapping.ID = "first"
	event.StubMapping.ScenarioName = "retry"
	event.StubMapping.RequiredScenarioState = "Started"
	event.StubMapping.NewScenarioState = "1"
	return stub, event
}

func TestWireAttemptEvidence(t *testing.T) {
	s, e := attemptFixture()
	a, err := s.attempt(e)
	if err != nil || a.responseErr != nil || a.bodyErr != nil || a.request.ID != e.ID ||
		a.request.Headers.Get("X-Trace") != "one" || !a.timed || a.start != 10 || a.end != 13 ||
		a.status != 503 || a.headers.Get("x-result") != "retry" || !slices.Equal(a.headers.Values("X-Tags"), []string{"a", "b"}) ||
		string(a.body) != "ok" || a.fault != "" {
		t.Fatal("missing or incorrect evidence for an observed reply")
	}
	for _, tc := range []struct {
		id, scenario, from, to string
		position               int
	}{
		{"first", "retry", "Started", "1", 1},
		{"middle", "retry", "1", "2", 2},
		{"last", "retry", "2", "", 3},
		{"middle", "other", "1", "2", 0},
		{"middle", "retry", "Started", "1", 0},
		{"middle", "retry", "", "2", 0},
		{"first", "retry", "Started", "", 0},
		{"last", "retry", "2", "3", 0},
	} {
		e.StubMapping.ID, e.StubMapping.ScenarioName = tc.id, tc.scenario
		e.StubMapping.RequiredScenarioState, e.StubMapping.NewScenarioState = tc.from, tc.to
		a, err := s.attempt(e)
		if err != nil || a.position != tc.position || tc.position == 0 && a.length != 0 || tc.position > 0 && a.length != 3 {
			t.Errorf("unexpected state evidence for %+v", tc)
		}
	}
	e.StubMapping.ID = "unrelated"
	if _, err := s.attempt(e); err == nil {
		t.Error("accepted foreign mapping")
	}
	e.StubMapping.ID = "first"
	*e.WasMatched = false
	if _, err := s.attempt(e); err == nil {
		t.Error("accepted unmatched event")
	}
}

func TestWireAttemptInterval(t *testing.T) {
	s, e := attemptFixture()
	for _, tc := range []struct {
		start, duration string
		ok              bool
	}{
		{"0", "0", true},
		{"9223372036854775806", "1", true},
		{"9223372036854775807", "1", false},
		{"1", "9223372036854775808", false},
		{"null", "1", false}, {"1", "null", false},
		{"-1", "1", false}, {"1", "-1", false},
		{"1.5", "0", false}, {"0", `"1"`, false},
	} {
		e.Request = fmt.Appendf(nil, `{"method":"GET","url":"/","loggedDate":%s}`, tc.start)
		e.Timing = fmt.Appendf(nil, `{"totalTime":%s}`, tc.duration)
		a, err := s.attempt(e)
		if err != nil || a.timed != tc.ok || (a.responseErr == nil) != tc.ok || a.request.Method != "GET" {
			t.Errorf("incorrect interval or response evidence for %+v", tc)
		}
	}
	e.Timing = json.RawMessage(`{"addedDelay":600,"processTime":1}`)
	a, err := s.attempt(e)
	if err != nil || a.responseErr == nil || a.timed || a.status != 0 || a.body != nil || a.position != 1 {
		t.Error("in-flight response must not supply a completed reply")
	}
}

func TestWireAttemptFaultAndUnavailableEvidence(t *testing.T) {
	s, e := attemptFixture()
	for _, raw := range []string{
		"", "null", "PRIVATE", "{}", `{"headers":{},"body":"ok"}`, `{"status":99}`,
		`{"status":600}`, `{"status":"503"}`, `{"status":200,"status":503}`,
		`{"status":200,"fault":"PRIVATE"}`,
	} {
		e.Response = json.RawMessage(raw)
		a, err := s.attempt(e)
		if err != nil || a.responseErr == nil || strings.Contains(a.responseErr.Error(), "PRIVATE") ||
			a.status != 0 || a.request.Method != "GET" || !a.timed || a.end != 13 {
			t.Error("bad response changed request or interval evidence, or exposed a value")
		}
	}
	for fault, want := range map[string]string{"CONNECTION_RESET_BY_PEER": "connectionReset", "EMPTY_RESPONSE": "emptyResponse"} {
		e.Response = fmt.Appendf(nil, `{"fault":%q,"status":200,"headers":{"X-Result":"PRIVATE"},"body":""}`, fault)
		e.Timing = nil
		a, err := s.attempt(e)
		if err != nil || a.responseErr != nil || a.fault != want || a.status != 0 || a.headers != nil || a.body != nil {
			t.Errorf("incorrect evidence for %s", fault)
		}
	}
}

func TestWireAttemptMissingHeaders(t *testing.T) {
	s, e := attemptFixture()
	for _, fields := range []string{"null", `{"bad key":"ok"}`, `{"X-Tag":[]}`, `{"X-Tag":[null]}`, `{"X-Tag":"bad\nvalue"}`} {
		e.Response = fmt.Appendf(nil, `{"status":200,"body":"ok","headers":%s}`, fields)
		a, err := s.attempt(e)
		if err != nil || a.responseErr != nil || a.headers != nil || a.status != 200 || string(a.body) != "ok" {
			t.Error("invalid headers must not supply header evidence or hide valid fields")
		}
	}
}

func TestWireAttemptBodyEvidence(t *testing.T) {
	s, e := attemptFixture()
	for _, tc := range []struct {
		fragment string
		size     int
		want     string
		failure  string
	}{
		{`"body":"é"`, 2, "é", ""},
		{`"bodyAsBase64":"","body":"wrong"`, 0, "", ""},
		{`"bodyAsBase64":"AP8="`, 2, "\x00\xff", ""},
		{`"bodyAsBase64":"PRIVATE","body":"ok"`, 2, "", "invalid"},
		{`"bodyAsBase64":null,"body":"ok"`, 2, "", "invalid"},
		{`"body":"ok"`, 3, "", "truncated"},
		{`"body":"ok"`, 1, "", "mismatch"},
		{`"body":"ok"`, -1, "", "unavailable"},
		{`"body":null`, 0, "", "unavailable"},
	} {
		if tc.size < 0 {
			delete(s.sizes, "first")
		} else {
			s.sizes["first"] = tc.size
		}
		e.Response = fmt.Appendf(nil, `{"status":200,"headers":{},%s}`, tc.fragment)
		a, err := s.attempt(e)
		if err != nil || a.responseErr != nil || a.status != 200 || a.headers == nil || (a.bodyErr == nil) != (tc.failure == "") ||
			a.bodyErr != nil && (!strings.Contains(a.bodyErr.Error(), tc.failure) || strings.Contains(a.bodyErr.Error(), "PRIVATE")) ||
			(a.body == nil) != (tc.failure != "") || string(a.body) != tc.want {
			t.Errorf("incorrect body evidence for expected result %q", tc.failure)
		}
	}
	const limit = 1 << 20
	for _, size := range []int{limit, limit + 1, limit + 3} {
		encoded := base64.StdEncoding.EncodeToString(make([]byte, size))
		body, err := recordedBody(map[string]any{"bodyAsBase64": encoded}, size, true)
		if size == limit && (err != nil || len(body) != size) || size > limit && (body != nil || err == nil || !strings.Contains(err.Error(), "1 MiB")) {
			t.Errorf("incorrect limit for %d bytes", size)
		}
	}
}
