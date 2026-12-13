package stepport

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type waitConfig struct {
	Timeout  time.Duration
	Interval time.Duration
}

func defaultWaitConfig() waitConfig {
	return waitConfig{Timeout: 5 * time.Second, Interval: 50 * time.Millisecond}
}

type pendingError struct{ error }

func (p pendingError) Unwrap() error { return p.error }

// Pending marks a temporary difference for Eventually. Return it directly
// from a read-only check. Pending(nil) is nil. Other errors stop the wait.
func Pending(err error) error {
	if err == nil {
		return nil
	}
	return pendingError{err}
}

// Eventually checks immediately and retries only a direct Pending result.
// A zero timeout uses assertions.wait.timeout. The deadline includes time
// spent checking. Pass the supplied context to any blocking operation.
// Keep writes, message consumption and other side effects outside the check.
func (s *Scenario) Eventually(ctx context.Context, timeout time.Duration, check func(context.Context) error) error {
	cfg := s.waitConfig()
	if timeout == 0 {
		timeout = cfg.Timeout
	}
	if timeout < 0 || check == nil {
		return errors.New("eventually requires a nonnegative timeout and a check")
	}
	start := time.Now()
	bounded, cancel := context.WithDeadline(ctx, start.Add(timeout))
	defer cancel()
	deadline, _ := bounded.Deadline()
	var last error
	attempts := 0
	for bounded.Err() == nil && time.Now().Before(deadline) {
		attempts++
		err := check(bounded)
		if bounded.Err() != nil || !time.Now().Before(deadline) {
			break
		}
		if _, pending := err.(pendingError); !pending {
			return s.protect(err)
		}
		last = err
		pause(bounded, cfg.Interval)
	}
	if ctx.Err() == context.Canceled {
		return context.Canceled
	}
	budget := max(deadline.Sub(start), 0)
	err := fmt.Errorf("condition not met within %s (%d checks): %w", budget, attempts, context.DeadlineExceeded)
	if last != nil {
		err = fmt.Errorf("%w, last difference: %w", err, s.protect(last))
	}
	return s.protect(err)
}

// Consistently requires every observation to succeed, including a final
// check started at or after the end of the window. A zero window uses
// assertions.wait.timeout. Each read has its own timeout and honours ctx.
// Use a retained history to detect events that occur between observations.
func (s *Scenario) Consistently(ctx context.Context, window time.Duration, check func(context.Context) error) error {
	cfg := s.waitConfig()
	if window == 0 {
		window = cfg.Timeout
	}
	if window < 0 || check == nil {
		return errors.New("consistently requires a nonnegative window and a check")
	}
	end := time.Now().Add(window)
	limit := end.Add(cfg.Timeout)
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		// A read started before the boundary may reflect an older snapshot.
		// Bound the last read separately so it has time to collect evidence.
		start := time.Now()
		final := !start.Before(end)
		deadline := start.Add(cfg.Timeout)
		if final {
			deadline = limit
		}
		err := observe(ctx, deadline, check)
		if err != nil {
			return s.protect(fmt.Errorf("condition failed during %s window (check %d): %w", window, attempt, s.protect(err)))
		}
		if final {
			return nil
		}
		pause(ctx, min(cfg.Interval, time.Until(end)))
	}
}

func (s *Scenario) waitConfig() waitConfig {
	if s.assertions.Wait == (waitConfig{}) {
		return defaultWaitConfig()
	}
	return s.assertions.Wait
}

func observe(ctx context.Context, deadline time.Time, check func(context.Context) error) error {
	read, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if err := read.Err(); err != nil {
		return err
	}
	err := check(read)
	if cause := read.Err(); cause != nil {
		return cause
	}
	// At the exact deadline the timer callback might not have run yet.
	if end, _ := read.Deadline(); !time.Now().Before(end) {
		return context.DeadlineExceeded
	}
	return err
}

func pause(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		return
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
