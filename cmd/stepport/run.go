package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/cucumber/godog"
)

// Store only the outcome and its checked source metadata. Godog errors and
// expanded scenario names can contain values from the service or fixtures.
type scenarioResult struct {
	elapsed       time.Duration
	stepFailure   string
	report        *failureReport
	cleanupFailed bool
	cancelled     bool
}

// execute reuses the validated configuration and feature bytes. Godog parses
// the contents again, so retain the filter and never supply filesystem paths.
func (s *selection) execute(ctx context.Context) ([]scenarioResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var failure error
	var steps int
	results := make([]scenarioResult, 0, len(s.scenarios))
	runner := godog.TestSuite{
		Name: "StepPort",
		Options: &godog.Options{
			FeatureContents: s.features, Tags: s.tags, DefaultContext: ctx,
			Concurrency: 1, Strict: true, StopOnFailure: true,
			// Formatter reports can include scenario data and response bodies.
			Format: "progress", Output: io.Discard, NoColors: true,
		},
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			start := time.Now()
			var result scenarioResult
			// Observe the error on each side of StepPort's cleanup hook.
			// Godog also includes errors returned by our own step hook.
			var beforeCleanup error
			sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
				beforeCleanup = err
				return ctx, nil
			})
			s.suite.Register(sc)
			// In sequential mode Godog visits steps in the order checked by
			// prepare, including background steps and expanded outline rows.
			sc.StepContext().After(func(ctx context.Context, _ *godog.Step, status godog.StepResultStatus, cause error) (context.Context, error) {
				if failure != nil {
					return ctx, nil
				}
				if steps >= len(s.steps) {
					failure = errors.New("unexpected step during execution")
					return ctx, failure
				}
				if status != godog.StepPassed {
					step := s.steps[steps]
					if s.details {
						result.report = step.executionReport(cause)
					}
					result.stepFailure = fmt.Sprintf("%s:%d: %s failed", step.file, step.line, step.id)
					failure = errors.New(result.stepFailure)
					if status == godog.StepSkipped {
						return ctx, failure
					}
				}
				steps++
				return ctx, nil
			})
			sc.After(func(ctx context.Context, scenario *godog.Scenario, err error) (context.Context, error) {
				if err != nil && err != beforeCleanup {
					result.cleanupFailed = true
					failure = errors.Join(failure, fmt.Errorf("%s: scenario cleanup failed", scenario.Uri))
				}
				result.cancelled = ctx.Err() != nil
				result.elapsed = time.Since(start)
				results = append(results, result)
				return ctx, nil
			})
		},
	}
	status := runner.Run()
	if err := errors.Join(ctx.Err(), failure); err != nil {
		return results, err
	}
	if status != 0 || len(results) != len(s.scenarios) || steps != len(s.steps) {
		return results, errors.New("selected scenarios did not complete successfully")
	}
	return results, nil
}
