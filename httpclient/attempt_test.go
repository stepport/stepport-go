package httpclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stepport/stepport-go"
)

func TestAttemptDeadline(t *testing.T) {
	for _, phase := range []string{beforeHeaders, bodyRead} {
		t.Run(phase, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const limit = 71 * time.Millisecond
				client := &http.Client{Timeout: limit, Transport: scriptedTransport(func(req *http.Request) (*http.Response, error) {
					time.Sleep(10 * time.Millisecond)
					if phase == beforeHeaders {
						<-req.Context().Done()
						return nil, req.Context().Err()
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(scriptedRead(func([]byte) (int, error) {
						<-req.Context().Done()
						return 0, req.Context().Err()
					}))}, nil
				})}
				req, err := http.NewRequestWithContext(t.Context(), "GET", "http://example.test", nil)
				if err != nil {
					t.Fatal(err)
				}
				trial := &attempt{}
				res, err := exchange(client, req, "test", trial)
				if err != nil || trial.kind != "timeout" || trial.phase != phase || trial.elapsed != limit ||
					res.status != 0 || res.body != nil || res.header != nil {
					t.Fatalf("expected a bounded %s timeout, got %+v, %v", phase, trial, err)
				}
				ctx := context.WithValue(t.Context(), stateKey{}, &state{attempt: trial})
				for _, d := range []time.Duration{limit - 1, limit, limit + 1} {
					err := checkAttemptElapsed(ctx, stepport.Arguments{Values: []string{d.String()}})
					if (err == nil) != (d >= limit) || err != nil && !strings.Contains(err.Error(), "took 71ms") {
						t.Errorf("unexpected result for %s: %v", d, err)
					}
				}
			})
		})
	}
}

func TestAttemptControls(t *testing.T) {
	for _, tc := range []struct {
		value  string
		mode   sendMode
		limit  time.Duration
		prefix int64
	}{
		{"10ms", attemptWithTimeout, 10 * time.Millisecond, 0},
		{"2s", attemptWithTimeout, time.Second, 0},
		{"1", cancelAfterPrefix, time.Second, 1},
		{"1048576", cancelAfterPrefix, time.Second, maxResponseBytes},
	} {
		target := target{timeout: time.Second}
		a, err := target.prepareAttempt(tc.mode, stepport.Arguments{Values: []string{"test", tc.value}})
		if err != nil || target.timeout != tc.limit || a.cancelAfter != tc.prefix {
			t.Errorf("invalid controls for %s: %+v, %s, %v", tc.value, a, target.timeout, err)
		}
	}
	for _, input := range []string{"PRIVATE", "-1", "0", "9223372036854775808", "1048577"} {
		for _, mode := range []sendMode{attemptWithTimeout, cancelAfterPrefix} {
			target := target{timeout: time.Second}
			if _, err := target.prepareAttempt(mode, stepport.Arguments{Values: []string{"test", input}}); err == nil || strings.Contains(err.Error(), "PRIVATE") {
				t.Errorf("invalid control accepted or disclosed: %s", input)
			}
		}
	}
}

func TestAttemptConnectionEvidence(t *testing.T) {
	for _, tc := range []struct {
		err       error
		connected bool
		want      string
	}{
		{io.EOF, true, "connection lost"},
		{io.ErrUnexpectedEOF, true, "connection lost"},
		{syscall.ECONNRESET, true, "connection lost"},
		{syscall.EPIPE, true, "connection lost"},
		{io.EOF, false, ""},
		{syscall.ECONNREFUSED, false, ""},
		{context.Canceled, true, ""},
		{errors.New("protocol error"), true, ""},
	} {
		var trial attempt
		ok := trial.capture(fmt.Errorf("private-error: %w", tc.err), beforeHeaders, time.Second, tc.connected)
		if ok != (tc.want != "") || trial.kind != tc.want {
			t.Errorf("unexpected classification: %v, %+v", tc.err, trial)
		}
	}
}

func TestCancelAfterPrefix(t *testing.T) {
	for _, tc := range []struct {
		name    string
		length  int64
		readErr error
		want    string
	}{
		{"known length", 4, nil, "cancelled"},
		{"chunked", -1, nil, "cancelled"},
		{"chunked final read", -1, io.EOF, ""},
		{"complete", 2, io.EOF, ""},
		{"truncation won", 4, io.ErrUnexpectedEOF, "incomplete body"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), "GET", "http://example.test", nil)
			if err != nil {
				t.Fatal(err)
			}
			var transportCtx context.Context
			reads := 0
			client := &http.Client{Transport: scriptedTransport(func(r *http.Request) (*http.Response, error) {
				transportCtx = r.Context()
				return &http.Response{StatusCode: 200, ContentLength: tc.length, Body: io.NopCloser(scriptedRead(func(p []byte) (int, error) {
					reads++
					switch reads {
					case 1:
						return copy(p, "P"), nil
					case 2:
						if tc.length != 2 && len(p) != 1 {
							t.Errorf("requested %d bytes past the first byte", len(p))
						}
						return copy(p, "A"), tc.readErr
					default:
						t.Fatal("read past the cancellation point")
						return 0, io.EOF
					}
				}))}, nil
			})}
			trial := &attempt{cancelAfter: 2}
			got, err := exchange(client, req, "test", trial)
			if err != nil || trial.kind != tc.want || reads != 2 {
				t.Fatalf("expected %q, got %+v and %v after %d reads", tc.want, trial, err, reads)
			}
			if tc.want == "" {
				if got.status != 200 || string(got.body) != "PA" {
					t.Error("lost a completed response")
				}
			} else if got.status != 0 || got.body != nil || trial.phase != bodyRead {
				t.Error("retained a partial response")
			}
			if !errors.Is(transportCtx.Err(), context.Canceled) || req.Context().Err() != nil {
				t.Error("expected only the request context to stop")
			}
		})
	}
}
