package main

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/stepport/stepport-go"
)

func TestSnippetExport(t *testing.T) {
	data, err := os.ReadFile("../../spec/snippets.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples map[string]snippet
	if err := json.Unmarshal(data, &examples); err != nil {
		t.Fatal(err)
	}

	t.Chdir(t.TempDir())
	export := func() string {
		t.Helper()
		var out, diag strings.Builder
		if code := run([]string{"snippets"}, &out, &diag); code != 0 || diag.Len() != 0 {
			t.Fatalf("snippets exited %d: %s", code, diag.String())
		}
		return out.String()
	}
	output := export()
	writeFile(t, "stepport.yaml", "httpclient: [private")
	t.Setenv("STEPPORT_HTTPCLIENT__BASEURL", "private")
	if export() != output || strings.Contains(output, "private") {
		t.Fatal("snippet export must be deterministic and independent of project data")
	}

	var got map[string]snippet
	if err := json.Unmarshal([]byte(output), &got); err != nil {
		t.Fatal(err)
	}
	steps, err := builtinSuite().Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != len(got) {
		t.Fatalf("got %d snippets, want %d", len(got), len(steps))
	}
	seen := make(map[string]bool)
	for _, step := range steps {
		s := got[step.ID]
		if s.Scope != "cucumber,gherkin" || s.Description != step.Usage ||
			s.Prefix != "sp-"+strings.ReplaceAll(step.ID, ".", "-") || seen[s.Prefix] {
			t.Errorf("unexpected metadata or duplicate prefix for %s: %+v", step.ID, s)
		}
		seen[s.Prefix] = true
	}
	for id, want := range examples {
		if !reflect.DeepEqual(got[id], want) {
			t.Errorf("%s: got %+v, want %+v", id, got[id], want)
		}
	}
}

func TestSnippetEscapesGherkinString(t *testing.T) {
	body, err := snippetBody(stepport.Step{
		Pattern: "I use {string} twice {int}",
		Example: `I use "a\\b\"c" twice 2`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := `I use "${1:a\\\\b\\"c}" twice ${2:2}`; len(body) != 1 || body[0] != want {
		t.Errorf("got %q, want %q", body, want)
	}
}

type failedOutput struct{}

func (failedOutput) Write([]byte) (int, error) {
	return 0, errors.New("private destination")
}

func TestSnippetWriteFailure(t *testing.T) {
	var diag strings.Builder
	code := run([]string{"snippets"}, failedOutput{}, &diag)
	if code != 1 || diag.Len() == 0 || strings.Contains(diag.String(), "private") {
		t.Errorf("expected safe write failure, got %d %q", code, diag.String())
	}
}
