package httpmock

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
)

func registerWindowChecks(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpmock.windowExact", Pattern: "the HTTP mock {string} call count over {string} should equal {int}",
		Usage:   "Require an exact number of calls since activation through the final read.",
		Example: `the HTTP mock "notify-customer" call count over "2s" should equal 1`,
	}, windowExact.check)
	r.Step(stepport.Step{
		ID: "httpmock.windowMinimum", Pattern: "the HTTP mock {string} call count over {string} should be at least {int}",
		Usage:   "Stop when the minimum number of calls since activation is observed.",
		Example: `the HTTP mock "notify-customer" call count over "2s" should be at least 1`,
	}, windowMinimum.check)
	r.Step(stepport.Step{
		ID: "httpmock.windowMaximum", Pattern: "the HTTP mock {string} call count over {string} should be at most {int}",
		Usage:   "Limit the number of calls since activation through the final read.",
		Example: `the HTTP mock "notify-customer" call count over "2s" should be at most 0`,
	}, windowMaximum.check)
}

type windowCount string

const (
	windowExact   windowCount = "exactly"
	windowMinimum windowCount = "at least"
	windowMaximum windowCount = "at most"
)

func (mode windowCount) check(ctx context.Context, args stepport.Arguments) error {
	sc, _ := stepport.FromContext(ctx)
	window, err := waitDuration(sc, args.Values[1])
	if err != nil {
		return err
	}
	want, err := strconv.Atoi(args.Values[2])
	if err != nil || want < 0 {
		return errors.New("HTTP mock call count out of range")
	}

	// All three checks need a fresh, bounded final read if still undecided.
	// Only a minimum can conclusively succeed before that read.
	minimumReached := errors.New("minimum reached")
	name := args.Values[0]
	var previous map[string]bool
	mismatch := func() error {
		return diagnostic.Compare(fmt.Errorf("HTTP mock %q: expected a call count of %s %d, got %d", name, mode, want, len(previous)), "calls", string(mode), int64(want), int64(len(previous)))
	}
	err = sc.Consistently(ctx, window, func(ctx context.Context) error {
		calls, err := recordedCalls(ctx, args)
		if err != nil {
			return err
		}
		current := make(map[string]bool, len(calls))
		for _, call := range calls {
			if call.ID == "" || current[call.ID] {
				return fmt.Errorf("HTTP mock %q: missing or duplicate journal event ID", name)
			}
			current[call.ID] = true
		}
		for id := range previous {
			if !current[id] {
				return fmt.Errorf("HTTP mock %q: journal lost an earlier event", name)
			}
		}
		previous = current
		switch {
		case mode == windowMinimum && len(current) >= want:
			return minimumReached
		case mode != windowMinimum && len(current) > want:
			return mismatch()
		default:
			return nil
		}
	})
	if errors.Is(err, minimumReached) {
		return nil
	}
	if err != nil {
		return waitError(name, err)
	}
	if mode != windowMaximum && len(previous) < want {
		return mismatch()
	}
	return nil
}

func waitDuration(sc *stepport.Scenario, raw string) (time.Duration, error) {
	value, err := sc.Interpolate(raw)
	if err != nil {
		return 0, err
	}
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		// ParseDuration quotes the input, which may come from the environment.
		return 0, errors.New("expected a positive HTTP mock wait duration")
	}
	return d, nil
}

func callWithin(ctx context.Context, args stepport.Arguments) error {
	sc, _ := stepport.FromContext(ctx)
	timeout, err := waitDuration(sc, args.Values[1])
	if err != nil {
		return err
	}
	err = sc.Eventually(ctx, timeout, func(ctx context.Context) error {
		calls, err := recordedCalls(ctx, args)
		switch {
		case errors.Is(err, errTransientJournal):
			return stepport.Pending(err)
		case err != nil:
			return err
		case len(calls) == 0:
			return stepport.Pending(diagnostic.Compare(errors.New("expected at least one call, got 0"), "calls", "at least", 1, 0))
		default:
			return nil
		}
	})
	return waitError(args.Values[0], err)
}

func noCallsFor(ctx context.Context, args stepport.Arguments) error {
	sc, _ := stepport.FromContext(ctx)
	window, err := waitDuration(sc, args.Values[1])
	if err != nil {
		return err
	}
	err = sc.Consistently(ctx, window, func(ctx context.Context) error {
		// A failed read cannot establish absence.
		return checkCount(ctx, args, 0)
	})
	return waitError(args.Values[0], err)
}

// The deadline may expire during the first journal read, before any
// provider diagnostic or count is available.
func waitError(name string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return fmt.Errorf("HTTP mock %q: %w", name, err)
	}
	return err
}
