package httpmock

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Timing samples from two loopback requests to WireMock 3.13.2-3, combined
// with a separate POST of a 25-byte gzip stream containing five UTF-8 bytes.
// The configured delay, first service time, start spacing and post-response
// gap are all different (120, 123, 159 and 36 milliseconds respectively).
func TestProviderMeasurementSamples(t *testing.T) {
	stub, first := attemptFixture()
	first.Request = json.RawMessage(`{"method":"GET","url":"/test","loggedDate":1797724115348,"bodyAsBase64":"","body":""}`)
	first.Timing = json.RawMessage(`{"addedDelay":120,"processTime":3,"responseSendTime":0,"serveTime":3,"totalTime":123}`)
	second := first
	second.ID = wireID()
	second.Request = json.RawMessage(`{"method":"POST","url":"/test","loggedDate":1797724115507,
		"headers":{"Content-Encoding":"gzip","Content-Length":"25"},"bodyAsBase64":"Y2Fmw6k=","body":"café"}`)
	second.Timing = json.RawMessage(`{"addedDelay":120,"processTime":0,"responseSendTime":0,"serveTime":0,"totalTime":120}`)
	var calls []recordedAttempt
	for _, event := range []wireEvent{second, first} {
		call, err := stub.attempt(event)
		if err != nil {
			t.Fatal(err)
		}
		calls = append(calls, call)
	}
	if err := orderAttempts(calls); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		check attemptCheck
		index int
		bound string
		pass  bool
	}{
		{attemptSize, 0, "0", true},
		{attemptSize, 1, "5", true},
		{attemptSize, 1, "25", false},
		{serviceMaximum, 0, "120ms", false},
		{serviceMinimum, 0, "123ms", true},
		{serviceMaximum, 0, "123ms", true},
		{serviceMaximum, 1, "120ms", true},
		{spacingMaximum, 1, "36ms", false},
		{spacingMaximum, 1, "159ms", true},
		{spacingMinimum, 1, "159ms", true},
		{spacingMaximum, 1, "1s", true},
		{spacingMinimum, 1, "2s", false},
	} {
		err := tc.check.compare(nil, calls, tc.index, []string{tc.bound})
		if (err == nil) != tc.pass {
			t.Errorf("unexpected result for %+v: %v", tc, err)
		}
	}
}

func TestCapturedBodySizeEvidence(t *testing.T) {
	stub, event := attemptFixture()
	// Missing replies do not erase captured bytes.
	event.Response, event.Timing = nil, nil
	for _, tc := range []struct {
		fields string
		size   int
	}{
		{`"body":"café"`, -1},
		{`"headers":{"Content-Length":"0"}`, -1},
		{`"bodyAsBase64":null,"body":""`, -1},
		{`"bodyAsBase64":[]`, -1},
		{`"bodyAsBase64":"YQ==","bodyAsBase64":""`, -1},
		{`"bodyAsBase64":"YR=="`, -1}, // Nonzero Base64 padding bits.
		{`"bodyAsBase64":"AP8=","body":"PRIVATE"`, 2},
		{`"bodyAsBase64":"YQ==","headers":{"Content-Length":"123"}`, 1},
		{`"bodyAsBase64":"eyAgfQ==","body":"{}"`, 4}, // Preserve JSON whitespace.
	} {
		event.Request = fmt.Appendf(nil, `{"method":"POST","url":"/",%s}`, tc.fields)
		a, err := stub.attempt(event)
		if err != nil {
			t.Fatal(err)
		}
		err = attemptSize.requestSize(a, fmt.Sprint(max(tc.size, 0)))
		if (err != nil) != (tc.size < 0) || err != nil && !strings.Contains(err.Error(), "unavailable") {
			t.Errorf("expected %d captured bytes, got %v", tc.size, err)
		}
	}
}

func TestProviderTimingEvidence(t *testing.T) {
	stub, event := attemptFixture()
	event.Timing = json.RawMessage(`{"totalTime":2,"totalTime":3}`)
	call, err := stub.attempt(event)
	if err != nil || call.timed {
		t.Fatal("duplicate service duration must not establish a measurement")
	}
	event.Timing = json.RawMessage(`{"totalTime":3}`)
	event.Request = json.RawMessage(`{"method":"GET","url":"/","loggedDate":1,"loggedDate":2}`)
	call, err = stub.attempt(event)
	if err != nil || call.timed {
		t.Fatal("duplicate timestamp must not establish a measurement")
	}

	// The complete state chain establishes the index, not the spacing.
	at := func(start int64, position int) recordedAttempt {
		return recordedAttempt{start: start, end: start + 10, timed: true, status: 200, position: position, length: 2}
	}
	for _, tc := range []struct {
		start int64
		want  string
	}{
		{9, "tied or reversed"},
		{10, "tied or reversed"},
		{11, ""},
		{20, ""},
		{21, "got 11ms"},
	} {
		calls := []recordedAttempt{at(tc.start, 2), at(10, 1)}
		if err := orderAttempts(calls); err != nil {
			t.Fatal(err)
		}
		err := spacingMaximum.providerTime(calls, 1, "10ms")
		if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("start %d: wanted %q, got %v", tc.start, tc.want, err)
		}
	}
	calls := []recordedAttempt{at(10, 1), at(11, 2)}
	calls[0].timed = false
	if err := spacingMinimum.providerTime(calls, 1, "1ms"); err == nil {
		t.Error("a verified sequence cannot supply missing timing")
	}
	for _, bound := range []string{"PRIVATE", "0.5ms", "-1ms", "9999999999999999999s"} {
		if err := serviceMinimum.providerTime(calls, 1, bound); err == nil || !strings.Contains(err.Error(), "whole milliseconds") || strings.Contains(err.Error(), bound) {
			t.Errorf("expected safe duration error, got %v", err)
		}
	}
}
