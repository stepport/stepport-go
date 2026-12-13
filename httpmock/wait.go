package httpmock

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/stepport/stepport-go"
)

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
			return stepport.Pending(errors.New("expected at least one call, got 0"))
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
