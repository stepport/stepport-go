package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"reflect"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gomodule/redigo/redis"
)

type testConn struct {
	redis.ConnWithContext
	commands          [][]any
	response          any
	readErr, closeErr error
	closed            int
}

func (c *testConn) Send(cmd string, args ...any) error {
	c.commands = append(c.commands, append([]any{cmd}, args...))
	return nil
}

func (c *testConn) DoContext(_ context.Context, cmd string, args ...any) (any, error) {
	if cmd != "" || len(args) != 0 {
		return nil, errors.New("unexpected command")
	}
	return c.response, c.readErr
}

func (*testConn) Err() error { return nil }

func (c *testConn) Close() error {
	c.closed++
	return c.closeErr
}

func transaction(value any, expiry, now int64) []any {
	clock := []any{[]byte(strconv.FormatInt(now/1000, 10)), []byte(strconv.FormatInt(now%1000*1000+999, 10))}
	return []any{"OK", "QUEUED", "QUEUED", "QUEUED", []any{value, expiry, clock}}
}

// Feed the portable observations through the real reader, including the
// incomplete stream whose first value would otherwise match.
func TestReadContract(t *testing.T) {
	data, err := os.ReadFile("../spec/redis.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Read struct {
			Key, ExpectedValue string
			BeforeCreateMs     int64
		}
		Exchanges []struct{ Observation struct{ ExpiresAtMs int64 } }
		Cases     []struct {
			Name, Outcome, Error string
			OnCreate             bool
			Value                *string
			ExpiresAtMs, NowMs   int64
		}
	}
	if json.Unmarshal(data, &spec) != nil || len(spec.Cases) == 0 || len(spec.Exchanges) != 2 {
		t.Fatal("invalid portable cases")
	}
	for _, tc := range spec.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			c := &testConn{}
			var value any
			if tc.Value != nil {
				value = []byte(*tc.Value)
			}
			anchor := spec.Exchanges[0].Observation.ExpiresAtMs
			if tc.OnCreate {
				anchor = 0
			}
			var dialErr error
			switch tc.Error {
			case "":
			case "deadline":
				c.readErr = context.DeadlineExceeded
			case "cancellation":
				c.readErr = context.Canceled
			case "connection":
				dialErr = errors.New("private host")
			case "stream":
				c.readErr = io.ErrUnexpectedEOF
			case "wrongType":
				value = redis.Error("WRONGTYPE private data")
				tc.NowMs, tc.ExpiresAtMs = spec.Read.BeforeCreateMs, anchor
			default:
				t.Fatal("unknown read failure")
			}
			c.response = transaction(value, tc.ExpiresAtMs, tc.NowMs)
			open := func(context.Context) (redis.Conn, error) { return c, dialErr }
			key := spec.Read.Key
			expiry, err := read(t.Context(), open, key, spec.Read.ExpectedValue, spec.Read.BeforeCreateMs, anchor)
			got := "match"
			if err != nil {
				got = err.Error()
			}
			if got != tc.Outcome || (err == nil && expiry != tc.ExpiresAtMs) {
				t.Fatalf("want %s, got %s", tc.Outcome, got)
			}
			want := [][]any{{"MULTI"}, {"GET", key}, {"PEXPIRETIME", key}, {"TIME"}, {"EXEC"}}
			if dialErr == nil && (c.closed != 1 || !reflect.DeepEqual(c.commands, want)) {
				t.Fatal("expected one closed read-only transaction on the exact key")
			}
		})
	}
}

func TestIncompleteRead(t *testing.T) {
	clock := []any{[]byte("100"), []byte("1")}
	ok := transaction([]byte("id"), 160000, 100000)
	for _, result := range []any{
		nil, ok[:4], []any{"OK", "QUEUED", "QUEUED", redis.Error("private"), ok[4]},
		[]any{"OK", "QUEUED", "QUEUED", "QUEUED", []any{[]byte("id")}},
	} {
		c := &testConn{response: result, closeErr: errors.New("private cleanup detail")}
		open := func(context.Context) (redis.Conn, error) { return c, nil }
		_, err := read(t.Context(), open, "key", "id", 100000, 0)
		if err == nil || err.Error() != "unavailable\nconnection cleanup failed" || c.closed != 1 {
			t.Fatal("expected both redacted failures")
		}
	}
	for _, reply := range [][]any{
		{nil, int64(-1), clock}, {redis.Error("NOPERM private"), int64(-1), clock},
		{[]byte("id"), "private", clock}, {[]byte("id"), int64(160000), nil},
		{[]byte("id"), int64(160000), []any{[]byte("99"), []byte("999999")}},
		{[]byte("id"), int64(160000), []any{[]byte("100"), []byte("1000000")}},
		{[]byte("id"), int64(160000), []any{[]byte("9223372036854776"), []byte("0")}},
		{redis.Error("WRONGTYPE private"), int64(160000), []any{[]byte("100")}},
	} {
		if _, err := compare(reply, "id", 100000, 0); err == nil || err.Error() != "unavailable" {
			t.Fatal("an inconsistent or incomplete reply cannot establish the outcome")
		}
	}
}

func TestReadDeadline(t *testing.T) {
	for _, tc := range []struct {
		budget, want time.Duration
	}{
		{5 * time.Second, time.Second},
		{150 * time.Millisecond, 150 * time.Millisecond},
	} {
		t.Run(tc.budget.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), tc.budget)
				defer cancel()
				start := time.Now()
				open := func(ctx context.Context) (redis.Conn, error) {
					time.Sleep(50 * time.Millisecond) // connection time counts against the same budget
					<-ctx.Done()
					return nil, ctx.Err()
				}
				_, err := read(ctx, open, "key", "id", 1, 0)
				if err == nil || err.Error() != "timeout" || time.Since(start) != tc.want {
					t.Fatal("expected the earlier deadline")
				}
			})
		})
	}
}

func TestInterruptedTransport(t *testing.T) {
	for _, outcome := range []string{"cancelled", "unavailable"} {
		t.Run(outcome, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			client, server := net.Pipe()
			defer func() { _ = server.Close() }()
			open := func(context.Context) (redis.Conn, error) { return redis.NewConn(client, 0, 0), nil }
			result := make(chan error, 1)
			go func() {
				_, err := read(ctx, open, "key", "id", 1, 0)
				result <- err
			}()
			if err := server.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatal(err)
			}
			// Consume the request and start a reply. Interrupt it only after
			// GET has returned the expected value.
			if _, err := server.Read(make([]byte, 1024)); err != nil {
				t.Fatal(err)
			}
			if _, err := fmt.Fprint(server, "+OK\r\n+QUEUED\r\n+QUEUED\r\n+QUEUED\r\n*3\r\n$2\r\nid\r\n"); err != nil {
				t.Fatal(err)
			}
			if outcome == "cancelled" {
				cancel()
			} else {
				_ = server.Close()
			}
			if err := <-result; err == nil || err.Error() != outcome {
				t.Fatalf("expected %s after partial reply, got %v", outcome, err)
			}
		})
	}
}
