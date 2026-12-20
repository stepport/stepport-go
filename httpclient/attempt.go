package httpclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"syscall"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
)

func (c client) registerAttempts(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpclient.attempt", Pattern: "I attempt an HTTP request to {string} with timeout {string}",
		Usage:   "Attempt a bodyless request within the shorter of the supplied and configured timeouts.",
		Example: `I attempt an HTTP request to "GET /test/receipt/stall-body" with timeout "500ms"`,
	}, func(ctx context.Context, args stepport.Arguments) error {
		return c.execute(ctx, args, attemptWithTimeout)
	})
	r.Step(stepport.Step{
		ID: "httpclient.cancel", Pattern: "I attempt an HTTP request to {string} and cancel after {int} body bytes",
		Usage:   "Cancel a bodyless request when the selected number of response bytes arrives before EOF.",
		Example: `I attempt an HTTP request to "GET /test/receipt/stall-prefix" and cancel after 2 body bytes`,
	}, func(ctx context.Context, args stepport.Arguments) error {
		return c.execute(ctx, args, cancelAfterPrefix)
	})
	r.Step(stepport.Step{
		ID: "httpclient.failure", Pattern: "the HTTP attempt should fail with {string} during {string}",
		Usage:   "Check the transport failure and phase of the last explicit attempt.",
		Example: `the HTTP attempt should fail with "incomplete body" during "body read"`,
	}, checkAttemptFailure)
	r.Step(stepport.Step{
		ID: "httpclient.attemptElapsed", Pattern: "the HTTP attempt should finish within {string}",
		Usage:   "Check the inclusive elapsed time through failure or completion of the last explicit attempt.",
		Example: `the HTTP attempt should finish within "1500ms"`,
	}, checkAttemptElapsed)
}

const (
	beforeHeaders = "before headers"
	bodyRead      = "body read"
)

// Keep only the control and bounded evidence. Never retain a raw transport
// error (which can contain the target), partial response, or live request.
type attempt struct {
	cancelAfter int64
	kind, phase string
	elapsed     time.Duration
}

func (t *target) prepareAttempt(mode sendMode, args stepport.Arguments) (*attempt, error) {
	switch mode {
	case attemptWithTimeout:
		limit, err := time.ParseDuration(args.Values[1])
		if err != nil || limit <= 0 {
			return nil, errors.New("expected a positive HTTP attempt timeout")
		}
		t.timeout = min(t.timeout, limit)
		return &attempt{}, nil
	case cancelAfterPrefix:
		n, err := strconv.ParseInt(args.Values[1], 10, 64)
		if err != nil || n < 1 || n > maxResponseBytes {
			return nil, fmt.Errorf("expected a cancellation point between 1 and %d body bytes", maxResponseBytes)
		}
		return &attempt{cancelAfter: n}, nil
	default:
		return nil, nil
	}
}

// An EOF during connection setup (for example, a failed TLS handshake)
// cannot establish that the peer disconnected during an HTTP exchange.
func (a *attempt) capture(err error, phase string, elapsed time.Duration, connected bool) bool {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		a.kind = "timeout"
	case !connected:
		return false
	case phase == bodyRead && errors.Is(err, io.ErrUnexpectedEOF):
		a.kind = "incomplete body"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET),
		errors.Is(err, syscall.ECONNABORTED), errors.Is(err, syscall.EPIPE):
		a.kind = "connection lost"
	default:
		return false
	}
	a.phase, a.elapsed = phase, elapsed
	return true
}

func lastAttempt(ctx context.Context, args stepport.Arguments) (*attempt, error) {
	if args.DocString != nil || args.Table != nil {
		return nil, errors.New("unexpected argument for HTTP attempt check")
	}
	a := ctx.Value(stateKey{}).(*state).attempt
	if a == nil {
		return nil, diagnostic.Mark(diagnostic.Selection, errors.New("no current HTTP attempt"))
	}
	return a, nil
}

func checkAttemptFailure(ctx context.Context, args stepport.Arguments) error {
	a, err := lastAttempt(ctx, args)
	if err != nil {
		return err
	}
	kind, phase := args.Values[0], args.Values[1]
	switch kind {
	case "timeout", "cancelled", "connection lost", "incomplete body":
	default:
		return errors.New("expected timeout, cancelled, connection lost or incomplete body")
	}
	if phase != beforeHeaders && phase != bodyRead {
		return errors.New("expected before headers or body read")
	}
	if a.kind == "" {
		return fmt.Errorf("expected HTTP %s during %s, got a completed response after %s", kind, phase, a.elapsed)
	}
	if a.kind != kind || a.phase != phase {
		return fmt.Errorf("expected HTTP %s during %s, got %s during %s after %s", kind, phase, a.kind, a.phase, a.elapsed)
	}
	return nil
}

func checkAttemptElapsed(ctx context.Context, args stepport.Arguments) error {
	a, err := lastAttempt(ctx, args)
	if err != nil {
		return err
	}
	limit, err := time.ParseDuration(args.Values[0])
	if err != nil || limit <= 0 {
		return errors.New("expected a positive duration for the HTTP attempt")
	}
	if a.elapsed > limit {
		return diagnostic.Compare(fmt.Errorf("expected HTTP attempt within %s, took %s", limit, a.elapsed), "ns", "at most", int64(limit), int64(a.elapsed))
	}
	return nil
}
