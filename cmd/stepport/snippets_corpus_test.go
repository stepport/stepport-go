package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

type paymentStep struct {
	*godog.Step
	file, scenario, keyword string
	snippet                 string
}

func expandSnippet(t *testing.T, id, body string) string {
	t.Helper()
	// Accept the editor defaults without resolving StepPort variables.
	slot := regexp.MustCompile(`\$\{[1-9][0-9]*:((?:\\[\\$}]|[^\\$}])*)\}`)
	escape := regexp.MustCompile(`\\[\\$}]|[$\\]`)
	text := slot.ReplaceAllString(body, "$1")
	text = escape.ReplaceAllStringFunc(text, func(token string) string {
		if len(token) == 1 {
			t.Fatalf("%s: unescaped snippet character %q", id, token)
		}
		return token[1:]
	})
	return text
}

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

	var feature strings.Builder
	defaults := make(map[string]string, len(catalogue))
	feature.WriteString("Feature: Completions\n  Scenario: Insert every step\n")
	for _, form := range catalogue {
		body := strings.Join(snippets[form.ID].Body, "\n")
		text := expandSnippet(t, form.ID, body)
		defaults[form.ID] = text
		plain, err := exampleLines(form, false)
		if err != nil || strings.Join(plain, "\n") != text {
			t.Fatalf("%s: CLI example differs from the expanded snippet: %v", form.ID, err)
		}
		fmt.Fprintf(&feature, "    Given %s\n", strings.ReplaceAll(text, "\n", "\n    "))
	}

	payments := passingSteps(t, "../../acceptance/features")
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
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
	examples := make(map[string]paymentStep, len(steps))
	for i, step := range steps {
		form := catalogue[i]
		if step.Text != form.Example {
			t.Fatalf("%s: got %q, want %q", form.ID, step.Text, form.Example)
		}
		match := slices.IndexFunc(payments, func(p paymentStep) bool {
			return p.Text == step.Text && reflect.DeepEqual(p.Argument, step.Argument)
		})
		if match == -1 || payments[match].scenario == "" {
			t.Fatalf("%s: no successful payment uses this step and argument", form.ID)
		}
		ex := payments[match]
		ex.snippet = ex.keyword + " " + defaults[form.ID]
		examples[form.ID] = ex
	}
	t.Run("task index", func(t *testing.T) { checkTaskIndex(t, root, catalogue, examples) })
}

func passingSteps(t *testing.T, path string) []paymentStep {
	t.Helper()
	features, err := (godog.TestSuite{Options: &godog.Options{
		Paths: []string{path}, Tags: "~@expected-failure",
	}}).RetrieveFeatures()
	if err != nil {
		t.Fatal(err)
	}
	var steps []paymentStep
	paymentID := regexp.MustCompile(`^@P[0-9]+$`)
	for _, feature := range features {
		for _, scenario := range feature.Pickles {
			var id string
			for _, tag := range scenario.Tags {
				if paymentID.MatchString(tag.Name) {
					if id != "" {
						t.Fatalf("%s: multiple payment IDs", scenario.Uri)
					}
					id = strings.TrimPrefix(tag.Name, "@")
				}
			}
			for _, step := range scenario.Steps {
				source := feature.FindStep(step.AstNodeIds[0])
				steps = append(steps, paymentStep{
					Step: step, file: filepath.Base(scenario.Uri), scenario: id,
					keyword: strings.TrimSpace(source.Keyword),
				})
			}
		}
	}
	return steps
}
