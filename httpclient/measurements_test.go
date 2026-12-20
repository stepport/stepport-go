package httpclient

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stepport/stepport-go"
)

func TestSelectedBodySize(t *testing.T) {
	s := &state{}
	ctx := context.WithValue(t.Context(), stateKey{}, s)
	check := func(b bound, value string) error {
		return b.checkSize(ctx, stepport.Arguments{Values: []string{value}})
	}
	if err := check(exact, "0"); err == nil {
		t.Error("no response counted as empty")
	}
	s.record("receipt", "GET", "", response{
		status: 200, body: []byte("café"), header: http.Header{"Content-Length": {"900"}},
	})
	s.record("", "GET", "", response{status: 204})
	if err := check(exact, "0"); err != nil {
		t.Fatal(err)
	}
	if err := selectResponse(ctx, stepport.Arguments{Values: []string{"receipt"}}); err != nil {
		t.Fatal(err)
	}
	for _, b := range []bound{exact, minimum, maximum} {
		for _, limit := range []string{"4", "5", "6"} {
			want := limit == "5" || b == minimum && limit == "4" || b == maximum && limit == "6"
			err := check(b, limit)
			if (err == nil) != want || err != nil && (!strings.Contains(err.Error(), string(b)+" "+limit+" bytes, got 5") ||
				strings.Contains(err.Error(), "café")) {
				t.Errorf("%s %s bytes: %v", b, limit, err)
			}
		}
	}
	for _, invalid := range []string{"-1", "9223372036854775808", "PRIVATE"} {
		if err := check(maximum, invalid); err == nil || strings.Contains(err.Error(), invalid) {
			t.Errorf("invalid byte count: %v", err)
		}
	}
}

type scriptedTransport func(*http.Request) (*http.Response, error)

func (f scriptedTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type scriptedRead func([]byte) (int, error)

func (read scriptedRead) Read(p []byte) (int, error) { return read(p) }

func scriptedExchange(t *testing.T, transport scriptedTransport) response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.test/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := exchange(&http.Client{Transport: transport}, req, "receipt", nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSelectedResponseTimes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A redirect contributes to the total but its body isn't the selected
		// one. The first successful Read is followed by a second delayed write.
		result := scriptedExchange(t, func(r *http.Request) (*http.Response, error) {
			time.Sleep(10 * time.Millisecond)
			httptrace.ContextClientTrace(r.Context()).GotFirstResponseByte()
			time.Sleep(20 * time.Millisecond)
			if r.URL.Path == "/start" {
				return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"/end"}}, Body: http.NoBody}, nil
			}
			read := 0
			body := scriptedRead(func(p []byte) (int, error) {
				time.Sleep(15 * time.Millisecond)
				read++
				switch read {
				case 1:
					return 0, nil
				case 2:
					return copy(p, "PA"), nil
				default:
					return copy(p, "ID"), io.EOF
				}
			})
			return &http.Response{StatusCode: 200, Body: io.NopCloser(body)}, nil
		})
		if result.status != 200 || string(result.body) != "PAID" {
			t.Fatal("unexpected final response")
		}
		s := &state{}
		ctx := context.WithValue(t.Context(), stateKey{}, s)
		s.record("receipt", "GET", "", result)
		// The clock can report zero even for real samples.
		instant := scriptedExchange(t, func(r *http.Request) (*http.Response, error) {
			httptrace.ContextClientTrace(r.Context()).GotFirstResponseByte()
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok"))}, nil
		})
		s.record("", "GET", "", instant)
		for _, phase := range []string{"first response byte", "first body byte"} {
			if err := maximum.checkTime(ctx, stepport.Arguments{Values: []string{phase, "0s"}}); err != nil {
				t.Error(err)
			}
		}
		if err := selectResponse(ctx, stepport.Arguments{Values: []string{"receipt"}}); err != nil {
			t.Fatal(err)
		}
		for phase, ms := range map[string]time.Duration{
			"first response byte": 10, "headers": 60, "first body byte": 90, "body read": 45, "completion": 105,
		} {
			want := ms * time.Millisecond
			for _, b := range []bound{minimum, maximum} {
				for _, d := range []time.Duration{want - 1, want, want + 1} {
					args := stepport.Arguments{Values: []string{phase, d.String()}}
					err := b.checkTime(ctx, args)
					pass := b == minimum && d <= want || b == maximum && d >= want
					if (err == nil) != pass || err != nil && !strings.Contains(err.Error(), string(b)+" "+d.String()+", got "+want.String()) {
						t.Errorf("%s %s %s, expected %s: %v", phase, b, d, want, err)
					}
				}
			}
		}
	})
}

func TestMissingResponseTimes(t *testing.T) {
	s := &state{}
	ctx := context.WithValue(t.Context(), stateKey{}, s)
	check := func(phase, value string) error {
		return maximum.checkTime(ctx, stepport.Arguments{Values: []string{phase, value}})
	}
	if err := check("headers", "1s"); err == nil {
		t.Fatal("checked a missing response")
	}
	s.last = scriptedExchange(t, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	})
	for _, tc := range []struct{ phase, limit, diagnostic string }{
		{"first body byte", "1s", "unavailable"},
		{"first response byte", "1s", "unavailable"},
		{"PRIVATE", "1s", "unknown"},
		{"completion", "PRIVATE", "nonnegative"},
		{"completion", "-1ns", "nonnegative"},
		{"headers", "9223372036854775808ns", "nonnegative"},
	} {
		if err := check(tc.phase, tc.limit); err == nil || !strings.Contains(err.Error(), tc.diagnostic) || strings.Contains(err.Error(), "PRIVATE") {
			t.Errorf("expected %s, got %v", tc.diagnostic, err)
		}
	}
}

func TestBankTimeoutBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Both replies have the P12 status and code. Only the first honours
		// the bank deadline instead of waiting for the full two-second delay.
		for _, delay := range []time.Duration{500 * time.Millisecond, 2 * time.Second} {
			const body = `{"code":"BANK_TIMEOUT"}`
			r := scriptedExchange(t, func(*http.Request) (*http.Response, error) {
				time.Sleep(delay)
				return &http.Response{StatusCode: 504, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			if r.status != 504 || string(r.body) != body {
				t.Fatal("unexpected bank timeout response")
			}
			ctx := context.WithValue(t.Context(), stateKey{}, &state{last: r})
			err := checkElapsed(ctx, stepport.Arguments{Values: []string{"1500ms"}})
			if (err == nil) != (delay == 500*time.Millisecond) {
				t.Errorf("P12 timeout after %v: %v", delay, err)
			}
		}
	})
}

func TestResponseDelivery(t *testing.T) {
	// Use a real transport to observe 103, chunk framing and automatic gzip.
	gzipBody := func(text string) []byte {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		if _, err := io.WriteString(w, text); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	const text = "café"
	encoded := gzipBody(text)
	limit := strings.Repeat("x", maxResponseBytes)
	compressed := map[string][]byte{
		"/gzip": encoded, "/limit": gzipBody(limit), "/oversize": gzipBody(limit + "x"),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/streamed":
			w.WriteHeader(http.StatusEarlyHints)
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			writeResponse(t, w, text)
		case "/short":
			w.Header().Set("Content-Length", "100")
			writeResponse(t, w, "PRIVATE")
		default:
			body := compressed[r.URL.Path]
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			if _, err := w.Write(body); err != nil {
				t.Error(err)
			}
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		path     string
		explicit bool
		want     string
		failure  string
	}{
		{"/streamed", false, text, ""},
		{"/gzip", false, text, ""},
		{"/gzip", true, string(encoded), ""},
		{"/limit", false, limit, ""},
		{"/short", false, "", "read response"},
		{"/oversize", false, "", "exceeds 1048576 bytes"},
	} {
		var hints bool
		ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{
			Got1xxResponse: func(code int, _ textproto.MIMEHeader) error {
				hints = code == 103
				return nil
			},
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if tc.explicit {
			req.Header.Set("Accept-Encoding", "gzip")
		}
		r, err := exchange(server.Client(), req, "receipt", nil)
		if tc.failure != "" {
			if err == nil || !strings.Contains(err.Error(), tc.failure) || strings.Contains(err.Error(), "PRIVATE") || r.status != 0 || r.body != nil {
				t.Errorf("%s: expected a safe failure without a partial sample, got %v", tc.path, err)
			}
			continue
		}
		if err != nil || r.status != 200 || string(r.body) != tc.want {
			t.Fatalf("%s: expected %d bytes, got %d, %v", tc.path, len(tc.want), len(r.body), err)
		}
		ctx = context.WithValue(ctx, stateKey{}, &state{last: r})
		if err := exact.checkSize(ctx, stepport.Arguments{Values: []string{strconv.Itoa(len(tc.want))}}); err != nil {
			t.Error(err)
		}
		if tc.path == "/streamed" && (!hints || r.header.Get("Content-Length") != "") {
			t.Error("expected informational response and no declared length")
		}
		if r.firstByte == nil || r.firstBody == nil || *r.firstByte > r.headersAt || *r.firstBody < r.headersAt || *r.firstBody > r.elapsed {
			t.Errorf("%s: missing or inconsistent milestones", tc.path)
		}
	}
}
