package stepport_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
)

type customPattern string

func (customPattern) Name() string { return "custom" }

func (p customPattern) Register(r *stepport.Registry) error {
	example := strings.NewReplacer("{string}", `"example"`, "{int}", "2")
	r.Step(stepport.Step{
		ID: "custom.id", Pattern: string(p),
		Usage: "Check a custom registration.", Example: example.Replace(string(p)),
	}, func(context.Context, stepport.Arguments) error { return nil })
	return nil
}

func readCorpus(t *testing.T, path string, target any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func corpusSuite() *stepport.Suite {
	s := stepport.New()
	s.Use(httpclient.New(), httpmock.New())
	return s
}

func TestPaymentCorpus(t *testing.T) {
	suite := corpusSuite()
	steps, err := suite.Catalogue()
	if err != nil {
		t.Fatal(err)
	}

	features, err := godog.TestSuite{
		Options: &godog.Options{Paths: []string{"acceptance/features"}},
	}.RetrieveFeatures()
	if err != nil {
		t.Fatal(err)
	}
	covered := make(map[string]bool)
	scenarios := 0
	for _, feature := range features {
		scenarios += len(feature.Pickles)
		for _, scenario := range feature.Pickles {
			expectedFailure := false
			for _, tag := range scenario.Tags {
				if tag.Name == "@expected-failure" {
					expectedFailure = true
					break
				}
			}
			for _, step := range scenario.Steps {
				matched, err := suite.Match(step.Text)
				if err != nil {
					line := feature.FindStep(step.AstNodeIds[0]).Location.Line
					t.Errorf("%s:%d (%s): %v", scenario.Uri, line, scenario.Name, err)
					continue
				}
				// Require each published example verbatim in a passing scenario.
				// The acceptance run exercises its actual fixtures, tables and Doc Strings.
				if !expectedFailure && step.Text == matched.Example {
					covered[matched.ID] = true
				}
			}
		}
	}
	if scenarios < 29 {
		t.Errorf("expected at least 29 payment scenarios, got %d", scenarios)
	}
	for _, step := range steps {
		if !covered[step.ID] {
			t.Errorf("%s (%s): no passing payment scenario uses %q", step.ID, step.Source, step.Example)
		}
	}
}

func TestStepMatchingVectors(t *testing.T) {
	var forms []stepport.Step
	readCorpus(t, "spec/steps.json", &forms)
	patterns := make(map[string]bool)
	for _, form := range forms {
		patterns[form.Pattern] = true
	}
	var cases []struct{ Text, Custom, Expected string }
	readCorpus(t, "spec/step-cases.json", &cases)
	if len(cases) == 0 {
		t.Fatal("spec/step-cases.json has no matching cases")
	}
	for _, c := range cases {
		t.Run(c.Text, func(t *testing.T) {
			s := corpusSuite()
			if c.Custom != "" {
				s.Use(customPattern(c.Custom))
				if patterns[c.Custom] {
					// Exact duplicates must fail earlier than other overlaps.
					err := s.Validate()
					if c.Expected != "ambiguous" || err == nil || !strings.Contains(err.Error(), "duplicate step") {
						t.Fatalf("expected a duplicate step at setup, got %v", err)
					}
					return
				}
			}
			got, err := s.Match(c.Text)
			result := got.ID
			switch {
			case errors.Is(err, stepport.ErrUndefined):
				result = "undefined"
			case errors.Is(err, stepport.ErrAmbiguous):
				result = "ambiguous"
			case err != nil:
				t.Fatal(err)
			case result == "custom.id":
				result = "custom"
			}
			if result != c.Expected {
				t.Fatalf("expected %s, got %s (%v)", c.Expected, result, err)
			}
		})
	}
}
