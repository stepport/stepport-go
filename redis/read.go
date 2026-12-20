package redis

import (
	"context"
	"errors"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gomodule/redigo/redis"
)

const lifetimeMS = 60_000

type connect func(context.Context) (redis.Conn, error)

func read(ctx context.Context, open connect, key, expected string, before, first int64) (expiry int64, err error) {
	err = observe(ctx, open, key, 0, func(reply any) error {
		var comparison error
		expiry, comparison = compare(reply, expected, before, first)
		return comparison
	})
	return expiry, err
}

// observe owns one connection and one deadline. Only the original replay
// reader uses GET. For named strings the inclusive end reads one extra
// byte, so even an exact match on a truncated prefix cannot succeed.
func observe(ctx context.Context, open connect, key string, limit int, check func(any) error) (err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return failure(ctx, ctx.Err())
	}
	conn, err := open(ctx)
	if err != nil {
		return failure(ctx, err)
	}
	defer func() {
		// Redigo closes on transport failures and returns the original
		// failure from Close. Only report a separate cleanup failure once.
		closed := conn.Err() != nil
		closeErr := conn.Close()
		if _, pending := err.(difference); err == nil || pending {
			if ctx.Err() != nil {
				err = failure(ctx, ctx.Err())
			} else if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
				// The timer callback may still be waiting to run. Do not use
				// a late difference as a reason to dial again.
				err = errors.New("timeout")
			}
		}
		if closeErr != nil && !closed {
			err = errors.Join(err, errors.New("connection cleanup failed"))
		}
	}()
	if ctx.Err() != nil {
		return failure(ctx, ctx.Err())
	}

	// Buffer the fixed transaction, then flush and read every response under
	// the same deadline. Never accept a partial reply or retry a failed read.
	for _, cmd := range []string{"MULTI", "GET", "PEXPIRETIME", "TIME", "EXEC"} {
		var args []any
		switch {
		case cmd == "GET" && limit > 0:
			cmd, args = "GETRANGE", []any{key, 0, limit}
		case cmd == "GET" || cmd == "PEXPIRETIME":
			args = []any{key}
		}
		if err := conn.Send(cmd, args...); err != nil {
			return failure(ctx, err)
		}
	}
	replies, err := redis.Values(redis.DoContext(conn, ctx, ""))
	if err != nil || ctx.Err() != nil {
		return failure(ctx, err)
	}
	if len(replies) != 5 || replies[0] != "OK" || replies[1] != "QUEUED" ||
		replies[2] != "QUEUED" || replies[3] != "QUEUED" {
		return errors.New("unavailable")
	}
	return check(replies[4])
}

func failure(ctx context.Context, err error) error {
	switch {
	case errors.Is(ctx.Err(), context.Canceled), errors.Is(err, context.Canceled):
		return errors.New("cancelled")
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return errors.New("timeout")
	default:
		return errors.New("unavailable")
	}
}

// A Redis TIME reply consists of decimal seconds and microseconds as bulk strings.
func milliseconds(reply any) (int64, bool) {
	parts, ok := reply.([]any)
	if !ok || len(parts) != 2 {
		return 0, false
	}
	sec, _ := parts[0].([]byte)
	usec, _ := parts[1].([]byte)
	s, err := strconv.ParseUint(string(sec), 10, 63)
	us, microErr := strconv.ParseUint(string(usec), 10, 20)
	if err != nil || microErr != nil || us >= 1_000_000 || s > (math.MaxInt64-us/1000)/1000 {
		return 0, false
	}
	return int64(s*1000 + us/1000), true
}

func compare(reply any, expected string, before, first int64) (int64, error) {
	parts, ok := reply.([]any)
	if !ok || len(parts) != 3 {
		return 0, errors.New("unavailable")
	}
	expiry, validExpiry := parts[1].(int64)
	now, validTime := milliseconds(parts[2])
	if !validTime || now < before || !validExpiry || expiry < -2 || expiry == 0 {
		return 0, errors.New("unavailable")
	}
	if parts[0] == nil && expiry == -2 {
		return 0, errors.New("missing")
	}
	value, ok := parts[0].([]byte)
	serverErr, _ := parts[0].(redis.Error)
	switch {
	case expiry == -2:
		return 0, errors.New("unavailable")
	case strings.HasPrefix(string(serverErr), "WRONGTYPE "):
		return 0, errors.New("wrongType")
	case !ok:
		return 0, errors.New("unavailable")
	case string(value) != expected:
		return 0, errors.New("mismatch")
	case expiry == -1:
		return 0, errors.New("persistent")
	case expiry <= now:
		return 0, errors.New("expired")
	case expiry-now > lifetimeMS || (first == 0 && expiry-before < lifetimeMS):
		return 0, errors.New("invalidTTL")
	case first != 0 && expiry != first:
		return 0, errors.New("changedExpiry")
	default:
		return expiry, nil
	}
}
