package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/stepport/stepport-go"
)

func registerCount(r *stepport.Registry, cfg Config, bindings map[string]Binding) {
	r.Step(stepport.Step{
		ID: "rabbitmq.count", Pattern: "the RabbitMQ observer {string} delivery count over {string} should equal {int}",
		Example: `the RabbitMQ observer "authorizations" delivery count over "2s" should equal 1`,
		Usage:   "Count all primary-route deliveries in a full window from observer readiness.",
	}, func(ctx context.Context, args stepport.Arguments) error {
		o := ctx.Value(observersKey{}).(observers)[args.Values[0]]
		if o == nil {
			return errors.New("RabbitMQ observer is not running")
		}
		o.clearSelection()
		duration, err := time.ParseDuration(args.Values[1])
		if err != nil || duration <= 0 || duration > cfg.MaxWait || args.Table != nil || args.DocString != nil {
			return errors.New("expected a valid bounded RabbitMQ window and count")
		}
		want, err := strconv.Atoi(args.Values[2])
		if err != nil || want > cfg.MaxDeliveries {
			return errors.New("expected a RabbitMQ count within the delivery limit")
		}
		return countDeliveries(ctx, o, bindings[args.Values[0]], duration, want)
	})
}

// Count every copy, regardless of IDs, headers, payload or fixture. Read only
// the append-only snapshots, including deliveries preceding the assertion.
func countDeliveries(ctx context.Context, o *observation, b Binding, duration time.Duration, want int) error {
	end := o.ready.Add(duration)
	timer := time.NewTimer(time.Until(end))
	defer timer.Stop()
	var selected selection
	seen, count := 0, 0
	failure := func(reason string) error {
		return fmt.Errorf("RabbitMQ observer %s primary route: %s (expected %d, observed %d, elapsed %s, window %s)",
			b.Name, reason, want, count, time.Since(o.ready), duration)
	}
	for {
		// A complete result needs a snapshot acquired at or after the end.
		// A timer firing between a read and a decision must force a new read.
		complete := !time.Now().Before(end)
		history, changed, err := o.snapshot()
		if err != nil {
			return fmt.Errorf("%w: %w", failure("incomplete observation"), err)
		}
		for ; seen < len(history); seen++ {
			d := &history[seen]
			if !d.at.Before(end) || d.exchange != b.Exchange || !primaryRoute(b.Key, d.routingKey) {
				continue
			}
			count++
			selected.include(d)
			if count > want {
				return failure("excess deliveries")
			}
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("%w: %w", failure("incomplete observation"), err)
		}
		if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
			return fmt.Errorf("%w: %w", failure("incomplete observation"), context.DeadlineExceeded)
		}
		if complete {
			if count < want {
				return failure("missing deliveries")
			}
			if _, err := o.freeze(ctx, selected, nil); err != nil {
				return fmt.Errorf("%w: %w", failure("incomplete observation"), err)
			}
			return nil
		}
		select {
		case <-timer.C:
		case <-changed:
		case <-ctx.Done():
		}
	}
}
