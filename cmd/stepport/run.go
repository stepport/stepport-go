package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/cucumber/godog"
)

// execute reuses the validated configuration and feature bytes. Godog parses
// the contents again, so retain the filter and never supply filesystem paths.
func (s *selection) execute(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var failure error
	var scenarios, steps int
	runner := godog.TestSuite{
		Name: "StepPort",
		Options: &godog.Options{
			FeatureContents: s.features, Tags: s.tags, DefaultContext: ctx,
			Concurrency: 1, Strict: true, StopOnFailure: true,
			// Formatter reports can include scenario data and response bodies.
			Format: "progress", Output: io.Discard, NoColors: true,
		},
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			s.suite.Register(sc)
			var stepErr error
			// In sequential mode Godog visits steps in the order checked by
			// prepare, including background steps and expanded outline rows.
			sc.StepContext().After(func(ctx context.Context, _ *godog.Step, status godog.StepResultStatus, err error) (context.Context, error) {
				if failure != nil {
					return ctx, nil
				}
				stepErr = err
				if steps >= len(s.steps) {
					failure = errors.New("unexpected step during execution")
					return ctx, failure
				}
				if status != godog.StepPassed {
					step := s.steps[steps]
					failure = fmt.Errorf("%s:%d: %s failed", step.file, step.line, step.id)
					if status == godog.StepSkipped {
						return ctx, failure
					}
				}
				steps++
				return ctx, nil
			})
			sc.After(func(ctx context.Context, scenario *godog.Scenario, err error) (context.Context, error) {
				// Godog passes the step error through unchanged unless an
				// earlier After hook (StepPort cleanup) added another error.
				if err != nil && err != stepErr {
					failure = errors.Join(failure, fmt.Errorf("%s: scenario cleanup failed", scenario.Uri))
				}
				scenarios++
				return ctx, nil
			})
		},
	}
	status := runner.Run()
	if err := errors.Join(ctx.Err(), failure); err != nil {
		return err
	}
	if status != 0 || scenarios != s.scenarios || steps != len(s.steps) {
		return errors.New("selected scenarios did not complete successfully")
	}
	return nil
}
