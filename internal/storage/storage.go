// Package storage shares bounded observations between optional readers.
// Neither reader needs to import the other or expose its snapshot in a template.
package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/stepport/stepport-go"
)

type key string

// Each reader owns its freshly decoded tree. The only way out is a copy
// made by Scenario.Set. A nil value is distinct from an absent observation.
type snapshot struct {
	name, binding string
	value         any
}

func Register(r *stepport.Registry, provider string) {
	r.Before(func(ctx context.Context) (context.Context, error) {
		s := new(snapshot)
		sc, _ := stepport.FromContext(ctx)
		sc.Cleanup(func(context.Context) error {
			*s = snapshot{}
			return nil
		})
		return context.WithValue(ctx, key(provider), s), nil
	})
}

// Clear invalidates the last observation before any validation or I/O.
// Legacy readers can run without a snapshot hook.
func Clear(ctx context.Context, provider string) {
	if s, ok := ctx.Value(key(provider)).(*snapshot); ok {
		*s = snapshot{}
	}
}

// Save takes ownership only after the entire read, comparison and cleanup.
func Save(ctx context.Context, provider, name, binding string, value any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s, ok := ctx.Value(key(provider)).(*snapshot)
	if !ok || name == "" {
		return errors.New("storage observation unavailable")
	}
	*s = snapshot{name, binding, value}
	return nil
}

func Capture(ctx context.Context, provider, name, binding, path, destination string) error {
	s, ok := ctx.Value(key(provider)).(*snapshot)
	if !ok || name == "" || name != s.name || binding != s.binding {
		return errors.New("no matching verified storage observation")
	}
	values, err := stepport.JSONPath(s.value, path)
	if err != nil || len(values) != 1 {
		return errors.New("expected exactly one storage field")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	sc, ok := stepport.FromContext(ctx)
	if !ok || sc.Set(destination, values[0]) != nil {
		return errors.New("cannot save storage field")
	}
	return nil
}

// Wait interpolates the duration once. The core owns the one deadline,
// retry classification, attempt count, interval and safe last difference.
func Wait(ctx context.Context, duration string, check func(context.Context) error) error {
	sc, ok := stepport.FromContext(ctx)
	if !ok {
		return errors.New("missing scenario")
	}
	raw, err := sc.Interpolate(duration)
	timeout, parseErr := time.ParseDuration(raw)
	if err != nil || parseErr != nil || timeout <= 0 {
		return errors.New("expected a positive storage wait duration")
	}
	start := time.Now()
	err = sc.Eventually(ctx, timeout, check)
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("storage wait elapsed %s: %w", time.Since(start), err)
	}
	return err
}
