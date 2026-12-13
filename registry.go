package stepport

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go/internal/config"
	"github.com/stepport/stepport-go/internal/pattern"
)

// Extension describes a named collection of configuration, hooks and steps.
// Register runs at suite setup. Store mutable test data in the scenario.
type Extension interface {
	Name() string
	Register(*Registry) error
}

// Step describes one operation. ID is qualified by the extension name.
// StepPort fills Owner and Source at registration time.
type Step struct {
	ID, Pattern, Usage, Example string
	Owner, Source               string
}

// Arguments holds ordered captures and an optional Gherkin argument.
// Values are unquoted strings or unsigned decimal digits.
type Arguments struct {
	Values    []string
	DocString *godog.DocString
	Table     *godog.Table
}

type definition struct {
	Step
	re  *regexp.Regexp
	run func(context.Context, Arguments) error
}

// Registry is scoped to one extension during Register.
type Registry struct {
	owner string
	cfg   *config.Config
	plan  *plan
	err   error
}

// Config decodes this extension's YAML section into a pointer to a struct.
func (r *Registry) Config(target any) error { return r.cfg.Decode(r.owner, target) }

// Fixtures returns the configured fixture root.
func (r *Registry) Fixtures() string { return r.cfg.Fixtures }

// Before installs a scenario setup hook. Return a derived context to share
// extension-private data with handlers. Use Scenario.Cleanup for teardown.
func (r *Registry) Before(fn func(context.Context) (context.Context, error)) {
	if fn == nil {
		r.err = errors.New("nil setup hook")
		return
	}
	r.plan.hooks = append(r.plan.hooks, hook{r.owner, fn})
}

// Step adds a portable pattern and its handler. Validate reports registration errors.
func (r *Registry) Step(step Step, run func(context.Context, Arguments) error) {
	if r.err != nil {
		return
	}
	_, file, line, _ := runtime.Caller(1)
	step.Owner = r.owner
	step.Source = fmt.Sprintf("%s:%d", filepath.Base(file), line)
	r.err = r.plan.add(step, run)
}

func (p *plan) add(step Step, run func(context.Context, Arguments) error) error {
	if !strings.HasPrefix(step.ID, step.Owner+".") || step.ID == step.Owner+"." ||
		strings.TrimSpace(step.Pattern) == "" || strings.TrimSpace(step.Usage) == "" ||
		strings.TrimSpace(step.Example) == "" || run == nil {
		return fmt.Errorf("%s: expected a qualified step ID, pattern, usage, example and handler", step.Source)
	}
	re, err := pattern.Compile(step.Pattern)
	if err != nil {
		return fmt.Errorf("%s (%s): %w", step.ID, step.Source, err)
	}
	if !re.MatchString(step.Example) {
		return fmt.Errorf("%s (%s): example does not match pattern", step.ID, step.Source)
	}
	for _, other := range p.steps {
		if other.ID == step.ID || other.Pattern == step.Pattern {
			return fmt.Errorf("duplicate step %s (%s) and %s (%s)", other.ID, other.Source, step.ID, step.Source)
		}
	}
	p.steps = append(p.steps, definition{step, re, run})
	return nil
}

// ErrUndefined and ErrAmbiguous classify failures to select exactly one step.
var (
	ErrUndefined = godog.ErrUndefined
	ErrAmbiguous = godog.ErrAmbiguous
)

func (p *plan) match(text string) (Step, error) {
	var result Step
	var candidates []string
	for _, d := range p.steps {
		if d.re.MatchString(text) {
			result = d.Step
			candidates = append(candidates, fmt.Sprintf("%s (%s)", d.ID, d.Source))
		}
	}
	switch len(candidates) {
	case 1:
		return result, nil
	case 0:
		return Step{}, fmt.Errorf("%w: %q", ErrUndefined, p.safe.Text(text))
	default:
		return Step{}, fmt.Errorf("%w: %q matches %s", ErrAmbiguous, p.safe.Text(text), strings.Join(candidates, ", "))
	}
}

// Match resolves a concrete step without its Gherkin keyword. It only sees
// definitions registered through this suite.
func (s *Suite) Match(text string) (Step, error) {
	if err := s.Validate(); err != nil {
		return Step{}, err
	}
	step, err := s.plan.match(text)
	return step, s.plan.safe.Error(err)
}

// Catalogue returns a copy in registration order, including built-in steps.
func (s *Suite) Catalogue() ([]Step, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	result := make([]Step, len(s.plan.steps))
	for i, d := range s.plan.steps {
		result[i] = d.Step
	}
	return result, nil
}
