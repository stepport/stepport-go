// Package stepport adds explicit extensions and isolated scenario state to Godog.
package stepport

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go/internal/config"
	"github.com/stepport/stepport-go/internal/redact"
)

// Suite is configured before use. Run suites sequentially.
type Suite struct {
	path       string
	paths      []string
	clock      func() time.Time
	random     io.Reader
	extensions []Extension
	plan       *plan
	err        error
}

// Option configures one suite.
type Option func(*Suite)

// WithConfig loads an explicit YAML file. Without this option no file is read.
func WithConfig(path string) Option { return func(s *Suite) { s.path = path } }

// WithPaths selects feature files or directories for Run. The default is features/.
func WithPaths(paths ...string) Option {
	return func(s *Suite) { s.paths = append([]string(nil), paths...) }
}

// WithClock supplies scenario dates and times. Observation deadlines always
// use elapsed time so freezing scenario data cannot block a wait.
func WithClock(now func() time.Time) Option { return func(s *Suite) { s.clock = now } }

// WithRandom supplies a byte stream shared by this suite's sequential scenarios.
func WithRandom(reader io.Reader) Option { return func(s *Suite) { s.random = reader } }

// New creates a suite with the built-in context steps.
func New(options ...Option) *Suite {
	s := &Suite{paths: []string{"features"}, clock: time.Now, random: rand.Reader}
	for _, opt := range options {
		opt(s)
	}
	return s
}

// Use appends extensions in setup order. Call it before validation or execution.
func (s *Suite) Use(extensions ...Extension) {
	s.extensions = append(s.extensions, extensions...)
	s.plan = nil
}

type plan struct {
	steps      []definition
	fixtures   string
	functions  map[string]func(*Scenario) (any, error)
	matchers   map[string]func(any) bool
	assertions assertionConfig
	hooks      []hook
	secrets    []string
	safe       *redact.Redactor
}

// Validate prepares the suite once, without starting scenarios or making requests.
func (s *Suite) Validate() error {
	if s.plan == nil {
		s.plan = &plan{}
		err := s.prepare()
		s.err = s.plan.safe.Error(err)
	}
	return s.err
}

func (s *Suite) prepare() (err error) {
	// Registration is extension code. A panic must invalidate this plan,
	// including on later calls to Validate.
	defer recoverError(&err)
	if s.clock == nil || s.random == nil {
		return errors.New("clock and random source are required")
	}
	cfg, err := config.Load(s.path)
	if err != nil {
		return err
	}
	s.plan.secrets = cfg.Secrets()
	s.plan.safe = redact.New(s.plan.secrets)
	s.plan.fixtures = cfg.Fixtures
	s.plan.assertions.Wait = defaultWaitConfig()
	if err := cfg.Decode("assertions", &s.plan.assertions); err != nil {
		return err
	}
	if err := s.plan.assertions.validate(); err != nil {
		return err
	}
	s.plan.functions = make(map[string]func(*Scenario) (any, error))
	s.plan.matchers = make(map[string]func(any) bool)
	core := &Registry{owner: "context", cfg: cfg, plan: s.plan}
	core.Step(Step{
		ID: "context.uuid", Pattern: "I generate a UUID as {string}",
		Usage: "Save a version 4 UUID in scenario state.", Example: `I generate a UUID as "customerId"`,
	}, func(ctx context.Context, args Arguments) error {
		sc, _ := FromContext(ctx)
		id, err := sc.UUID()
		if err != nil {
			return err
		}
		return sc.Set(args.Values[0], id)
	})
	if core.err != nil {
		return core.err
	}
	names := map[string]bool{"context": true, "fixtures": true, "assertions": true}
	for _, ext := range s.extensions {
		if ext == nil {
			return errors.New("nil extension")
		}
		name := ext.Name()
		if strings.TrimSpace(name) == "" || strings.ContainsAny(name, ". \t\n\r") {
			return fmt.Errorf("invalid extension name %q", name)
		}
		if names[name] {
			return fmt.Errorf("duplicate or reserved extension name %q", name)
		}
		names[name] = true
		r := &Registry{owner: name, cfg: cfg, plan: s.plan}
		registrationErr := ext.Register(r)
		if err := errors.Join(registrationErr, r.err); err != nil {
			return fmt.Errorf("register %s: %w", name, err)
		}
	}
	return cfg.Validate()
}

// Run checks all selected steps before executing the suite. Use Register for
// an existing Godog runner that owns its own options and custom definitions.
func (s *Suite) Run(t *testing.T) {
	t.Helper()
	if err := s.run(t.Context()); err != nil {
		t.Errorf("StepPort: %v", err)
	}
}

func (s *Suite) run(ctx context.Context) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var report bytes.Buffer
	runner := godog.TestSuite{
		Name:                "StepPort",
		ScenarioInitializer: s.Register,
		Options: &godog.Options{
			Paths: s.paths, Tags: "~@expected-failure", Strict: true, Concurrency: 1,
			DefaultContext: ctx, Output: &report, NoColors: true, Format: "progress",
		},
	}
	// Preflight the whole selection before running the first setup hook.
	features, err := runner.RetrieveFeatures()
	if err != nil {
		return s.plan.safe.Error(err)
	}
	total := 0
	for _, feature := range features {
		for _, pickle := range feature.Pickles {
			total++
			for _, step := range pickle.Steps {
				if _, err := s.plan.match(step.Text); err != nil {
					loc := feature.FindStep(step.AstNodeIds[0]).Location
					return s.plan.safe.Error(fmt.Errorf("%s:%d: %w", feature.Uri, loc.Line, err))
				}
			}
		}
	}
	if total == 0 {
		return errors.New("no scenarios selected")
	}
	// Godog TestingT writes raw errors directly to subtests. Buffer the
	// formatter instead so credentials cannot cross output chunk boundaries.
	if status := runner.Run(); status != 0 {
		return errors.New(s.plan.safe.Text(fmt.Sprintf("Godog exited with status %d\n%s", status, report.String())))
	}
	return nil
}
