package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

func TestSnippetPaymentExamples(t *testing.T) {
	var out, diag strings.Builder
	if run([]string{"snippets"}, &out, &diag) != 0 {
		t.Fatal(diag.String())
	}
	var snippets map[string]struct{ Body []string }
	if err := json.Unmarshal([]byte(out.String()), &snippets); err != nil {
		t.Fatal(err)
	}
	catalogue, err := builtinSuite().Catalogue()
	if err != nil {
		t.Fatal(err)
	}

	// Accept the editor defaults without resolving StepPort variables.
	slot := regexp.MustCompile(`\$\{[1-9][0-9]*:((?:\\[\\$}]|[^\\$}])*)\}`)
	escape := regexp.MustCompile(`\\[\\$}]|[$\\]`)
	var feature strings.Builder
	feature.WriteString("Feature: Completions\n  Scenario: Insert every step\n")
	for _, form := range catalogue {
		body := strings.Join(snippets[form.ID].Body, "\n    ")
		text := slot.ReplaceAllString(body, "$1")
		text = escape.ReplaceAllStringFunc(text, func(token string) string {
			if len(token) == 1 {
				t.Fatalf("%s: unescaped snippet character %q", form.ID, token)
			}
			return token[1:]
		})
		fmt.Fprintf(&feature, "    Given %s\n", text)
	}

	payments := passingSteps(t, "../../acceptance/features")
	t.Chdir(t.TempDir())
	writeFile(t, "stepport.yaml", "{}")
	writeFile(t, "defaults.feature", feature.String())
	out.Reset()
	want := fmt.Sprintf("Checked 1 scenario, %d steps.\n", len(catalogue))
	if run([]string{"check", "defaults.feature"}, &out, &diag) != 0 || out.String() != want {
		t.Fatalf("checking expanded defaults: got %q %q, want %q", out.String(), diag.String(), want)
	}
	steps := passingSteps(t, "defaults.feature")
	if len(steps) != len(catalogue) {
		t.Fatalf("expanded %d steps, want %d", len(steps), len(catalogue))
	}
	for i, step := range steps {
		form := catalogue[i]
		if step.Text != form.Example {
			t.Errorf("%s: got %q, want %q", form.ID, step.Text, form.Example)
		}
		if !slices.ContainsFunc(payments, func(p *godog.Step) bool {
			return p.Text == step.Text && reflect.DeepEqual(p.Argument, step.Argument)
		}) {
			t.Errorf("%s: no successful payment uses this step and argument", form.ID)
		}
	}
}

func passingSteps(t *testing.T, path string) []*godog.Step {
	t.Helper()
	features, err := (godog.TestSuite{Options: &godog.Options{
		Paths: []string{path}, Tags: "~@expected-failure",
	}}).RetrieveFeatures()
	if err != nil {
		t.Fatal(err)
	}
	var steps []*godog.Step
	for _, feature := range features {
		for _, scenario := range feature.Pickles {
			steps = append(steps, scenario.Steps...)
		}
	}
	return steps
}
