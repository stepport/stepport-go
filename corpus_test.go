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
)

// Register only the draft vocabulary. No HTTP behavior is under test here.
type corpusExtension struct {
	name  string
	forms []stepport.Step
}

func (e corpusExtension) Name() string { return e.name }

func (e corpusExtension) Register(r *stepport.Registry) error {
	example := strings.NewReplacer("{string}", `"example"`, "{int}", "2")
	for _, form := range e.forms {
		if strings.HasPrefix(form.ID, e.name+".") {
			form.Usage = form.Pattern
			form.Example = example.Replace(form.Pattern)
			r.Step(form, func(context.Context, stepport.Arguments) error { return nil })
		}
	}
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

func corpusSuite(forms []stepport.Step) *stepport.Suite {
	s := stepport.New() // context.uuid comes from the built-in extension.
	s.Use(corpusExtension{"httpclient", forms}, corpusExtension{"httpmock", forms})
	return s
}

func TestPaymentCorpus(t *testing.T) {
	var forms []stepport.Step
	readCorpus(t, "spec/steps.json", &forms)
	suite := corpusSuite(forms)
	if err := suite.Validate(); err != nil {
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
			for _, step := range scenario.Steps {
				matched, err := suite.Match(step.Text)
				if err != nil {
					line := feature.FindStep(step.AstNodeIds[0]).Location.Line
					t.Errorf("%s:%d (%s): %v", scenario.Uri, line, scenario.Name, err)
					continue
				}
				covered[matched.ID] = true
			}
		}
	}
	if scenarios < 27 {
		t.Errorf("expected at least 27 payment scenarios, got %d", scenarios)
	}
	for _, form := range forms {
		if !covered[form.ID] {
			t.Errorf("no payment scenario covers %s", form.ID)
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
			s := corpusSuite(forms)
			if c.Custom != "" {
				s.Use(corpusExtension{"custom", []stepport.Step{{ID: "custom.id", Pattern: c.Custom}}})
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
