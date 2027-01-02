package stepport

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go/internal/pattern"
	"github.com/stepport/stepport-go/internal/redact"
)

type scenarioKey struct{}
type stepKey struct{}

type hook struct {
	owner string
	setup func(context.Context) (context.Context, error)
}

// FromContext returns the current scenario for both native and StepPort steps.
func FromContext(ctx context.Context) (*Scenario, bool) {
	sc, ok := ctx.Value(scenarioKey{}).(*Scenario)
	return sc, ok
}

// Cleanup schedules teardown in reverse acquisition order, even if setup
// subsequently fails. Cleanup receives the context without cancellation.
func (s *Scenario) Cleanup(fn func(context.Context) error) {
	s.cleanups = append(s.cleanups, fn)
}

// Register attaches this suite to a Godog scenario initializer. Use Strict
// mode to detect clashes with definitions installed directly on sc.
func (s *Suite) Register(sc *godog.ScenarioContext) {
	if err := s.Validate(); err != nil {
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) { return ctx, err })
		return
	}
	p := s.plan
	// Godog invokes ScenarioInitializer for each scenario. Keep a fallback
	// here so even a native step that drops its context cannot strand resources.
	var setupContext context.Context
	sc.Before(func(ctx context.Context, pickle *godog.Scenario) (context.Context, error) {
		state := newScenario(s.clock, s.random)
		state.fixtures, state.functions = p.fixtures, p.functions
		state.matchers, state.assertions = p.matchers, p.assertions
		state.secrets = slices.Clip(p.secrets)
		ctx = redact.WithSecrets(ctx, &state.secrets)
		ctx = context.WithValue(ctx, scenarioKey{}, state)
		defer func() { setupContext = ctx }()
		for i, step := range pickle.Steps {
			if _, err := p.match(step.Text); errors.Is(err, ErrAmbiguous) {
				return ctx, p.safe.Error(fmt.Errorf("%s: scenario %q step %d: %w", pickle.Uri, pickle.Name, i+1, err))
			}
		}
		for _, h := range p.hooks {
			if err := ctx.Err(); err != nil {
				return ctx, err
			}
			next, err := setup(ctx, h)
			if next != nil {
				if current, _ := FromContext(next); current != state {
					return ctx, fmt.Errorf("%s: setup must derive its context from the supplied context", h.owner)
				}
				ctx = next
			}
			if err != nil {
				return ctx, state.protect(fmt.Errorf("%s setup: %w", h.owner, err))
			}
		}
		return ctx, ctx.Err()
	})
	sc.StepContext().Before(func(ctx context.Context, step *godog.Step) (context.Context, error) {
		return context.WithValue(ctx, stepKey{}, step), ctx.Err()
	})
	for _, d := range p.steps {
		sc.Step(d.re, func(ctx context.Context) error {
			step, _ := ctx.Value(stepKey{}).(*godog.Step)
			if step == nil {
				return errors.New("missing Godog step context")
			}
			err := d.invoke(ctx, step)
			if err != nil {
				state, _ := FromContext(setupContext)
				// A step ending in a credential name can look like a header.
				// Delimit its ID so redaction still checks the actual message.
				label := d.ID
				if redact.SensitiveKey(label[strings.LastIndexByte(label, '.')+1:]) {
					label = "[" + label + "]"
				}
				return state.protect(fmt.Errorf("%s: %w", label, err))
			}
			return ctx.Err()
		})
	}
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		// Godog already carries the setup/step failure. Return only cleanup errors.
		var failures []error
		acquired, _ := FromContext(setupContext)
		if state, ok := FromContext(ctx); !ok || state != acquired {
			failures = append(failures, errors.New("a Godog callback replaced the StepPort context"))
			ctx = setupContext
		}
		for i := len(acquired.cleanups) - 1; i >= 0; i-- {
			if err := cleanup(context.WithoutCancel(ctx), acquired.cleanups[i]); err != nil {
				failures = append(failures, fmt.Errorf("cleanup: %w", err))
			}
		}
		acquired.cleanups = nil
		return ctx, acquired.protect(errors.Join(failures...))
	})
}

// Isolate callback panics so a failing cleanup cannot prevent later cleanups.
func recoverError(err *error) {
	if v := recover(); v != nil {
		*err = fmt.Errorf("panic: %v", v)
	}
}

func setup(ctx context.Context, h hook) (next context.Context, err error) {
	defer recoverError(&err)
	return h.setup(ctx)
}

func cleanup(ctx context.Context, fn func(context.Context) error) (err error) {
	defer recoverError(&err)
	return fn(ctx)
}

func (d definition) invoke(ctx context.Context, step *godog.Step) (err error) {
	defer recoverError(&err)
	values, err := pattern.Values(d.re, step.Text)
	if err != nil {
		return err
	}
	args := Arguments{Values: values}
	if step.Argument != nil {
		args.DocString = step.Argument.DocString
		args.Table = step.Argument.DataTable
	}
	return d.run(ctx, args)
}
