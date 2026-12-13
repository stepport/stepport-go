package core_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

type checks struct{}

func (checks) Name() string { return "checks" }

func (checks) Register(r *stepport.Registry) error {
	var cfg struct {
		AllowNull bool `yaml:"allowNull"`
	}
	if err := r.Config(&cfg); err != nil {
		return err
	}
	r.Step(stepport.Step{
		ID: "checks.present", Pattern: "I have a value named {string}",
		Usage: "Check that a scenario value exists.", Example: `I have a value named "customerId"`,
	}, func(ctx context.Context, args stepport.Arguments) error {
		return present(ctx, args.Values[0], cfg.AllowNull)
	})
	return nil
}

func present(ctx context.Context, name string, allowNull bool) error {
	sc, ok := stepport.FromContext(ctx)
	if !ok {
		return fmt.Errorf("missing StepPort context")
	}
	value, found := sc.Get(name)
	if !found || (value == nil && !allowNull) {
		return fmt.Errorf("missing value %q", name)
	}
	return nil
}

func TestStandalone(t *testing.T) {
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(checks{})
	suite.Run(t)
}

// The existing suite owns the second step and its Godog options.
func TestExistingGodog(t *testing.T) {
	suite := stepport.New()
	if err := suite.Validate(); err != nil {
		t.Fatal(err)
	}
	var ran bool
	runner := godog.TestSuite{
		Name: "identity",
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			suite.Register(sc)
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				ran = true
				return ctx, nil
			})
			sc.Step(`^I have a value named "([^"]+)"$`, func(ctx context.Context, name string) error {
				return present(ctx, name, false)
			})
		},
		Options: &godog.Options{TestingT: t, Format: "progress", Strict: true, Concurrency: 1, Paths: []string{"features"}},
	}
	if status := runner.Run(); status != 0 {
		t.Fatalf("Godog exited with status %d", status)
	}
	if !ran {
		t.Fatal("no identity scenario ran")
	}
}

// Example_catalogue renders the registered forms in stable order.
func Example_catalogue() {
	suite := stepport.New()
	suite.Use(checks{})
	steps, err := suite.Catalogue()
	if err != nil {
		panic(err)
	}
	for _, step := range steps {
		fmt.Printf("%s | %s | %s\n", step.ID, step.Usage, step.Example)
	}
	// Output:
	// context.uuid | Save a version 4 UUID in scenario state. | I generate a UUID as "customerId"
	// checks.present | Check that a scenario value exists. | I have a value named "customerId"
}
