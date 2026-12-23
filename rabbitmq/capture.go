package rabbitmq

import (
	"context"
	"errors"
	"time"

	"github.com/stepport/stepport-go"
)

// History entries are immutable. Keep the delivery selected by the check
// so later captures never scan the history again.
type selection struct {
	only      *delivery
	ambiguous bool
}

func (s *selection) include(d *delivery) {
	if s.only != nil || s.ambiguous {
		s.only, s.ambiguous = nil, true
		return
	}
	s.only = d
}

func (o *observation) clearSelection() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.selected = selection{}
}

// For eventual receipt, include arrivals during comparison before committing
// a unique selection. A closed count window cannot acquire new candidates.
func (o *observation) freeze(ctx context.Context, s selection, changed <-chan struct{}) (bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.terminal != nil {
		return false, o.terminal
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return false, context.DeadlineExceeded
	}
	if changed != nil && o.changed != changed && !s.ambiguous {
		return false, nil
	}
	o.selected = s
	return true, nil
}

func capture(ctx context.Context, args stepport.Arguments) error {
	o := ctx.Value(observersKey{}).(observers)[args.Values[0]]
	if o == nil {
		return errors.New("RabbitMQ observer is not running")
	}
	if args.Table != nil || args.DocString != nil {
		return errors.New("expected only a RabbitMQ observer, field and variable")
	}
	o.mu.Lock()
	selected := o.selected
	o.mu.Unlock()
	if selected.ambiguous {
		return errors.New("ambiguous RabbitMQ delivery: expected exactly one verified event")
	}
	if selected.only == nil {
		return errors.New("no verified RabbitMQ delivery")
	}

	event, err := envelope(*selected.only)
	if err != nil {
		return err
	}
	values, err := stepport.JSONPath(event, args.Values[1])
	if err != nil || len(values) != 1 || values[0] == nil {
		return errors.New("expected exactly one non-null RabbitMQ field")
	}
	// Evidence loss during decoding or selection must not replace a value.
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.selected.only != selected.only || o.terminal != nil {
		return errors.New("no verified RabbitMQ delivery")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	sc, ok := stepport.FromContext(ctx)
	if !ok || sc.Set(args.Values[2], values[0]) != nil {
		return errors.New("cannot save RabbitMQ field")
	}
	return nil
}
