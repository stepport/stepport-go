package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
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
		if s.Scope != "cucumber,gherkin" || !strings.Contains(s.Description, step.Usage) ||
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
	body, err := exampleLines(stepport.Step{
		Pattern: "I use {string} twice {int}",
		Example: `I use "a\\b\"c" twice 2`,
	}, true)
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

func snippetOutput(t *testing.T, args ...string) string {
	t.Helper()
	var out, diag strings.Builder
	if code := run(append([]string{"snippets"}, args...), &out, &diag); code != 0 || diag.Len() != 0 {
		t.Fatalf("snippets %v: exit %d, stderr %q", args, code, diag.String())
	}
	return out.String()
}

func TestGuidedSnippets(t *testing.T) {
	guide, err := loadGuide()
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	data := snippetOutput(t, "--guided")
	writeFile(t, "stepport.yaml", "httpclient: [private")
	t.Setenv("STEPPORT_HTTPCLIENT__BASEURL", "private")
	if data != snippetOutput(t, "--guided") || strings.Contains(data, "private") {
		t.Fatal("guided output depends on the project")
	}
	var plain map[string]snippet
	if err := json.Unmarshal([]byte(snippetOutput(t)), &plain); err != nil {
		t.Fatal(err)
	}
	var guided map[string]json.RawMessage
	if err := json.Unmarshal([]byte(data), &guided); err != nil {
		t.Fatal(err)
	}
	if len(guided) != len(plain)+2 {
		t.Fatalf("expected one guided entry per step and two starters, got %d", len(guided))
	}
	prefixes := map[string]bool{"sp-health": true, "sp-payment": true}
	for _, f := range guide.families {
		for _, id := range f.Steps {
			var item struct {
				Prefix, Body       []string
				Scope, Description string
			}
			if err := json.Unmarshal(guided[id], &item); err != nil {
				t.Fatalf("%s: %v", id, err)
			}
			original := plain[id]
			if len(item.Prefix) != 2 || item.Prefix[0] != original.Prefix || !strings.HasPrefix(item.Prefix[1], "sp-"+f.ID) ||
				!reflect.DeepEqual(item.Body, original.Body) || item.Scope != original.Scope ||
				item.Description != original.Description || !strings.Contains(item.Description, f.Scope) {
				t.Errorf("guided entry does not preserve %s or expose its family", id)
			}
			for _, prefix := range item.Prefix {
				if prefixes[prefix] {
					t.Errorf("duplicate prefix %s", prefix)
				}
				prefixes[prefix] = true
			}
		}
	}
	for _, prefix := range []string{"sp-options-headers", "sp-send", "sp-send-file", "sp-result-status", "sp-window-exact"} {
		if !prefixes[prefix] {
			t.Errorf("missing guided prefix %s", prefix)
		}
	}
	for _, id := range []string{"httpclient.sendInline", "httpmock.enableInline"} {
		if !strings.Contains(plain[id].Description, "Negative example") {
			t.Errorf("missing warning on %s", id)
		}
	}
	if !strings.Contains(plain["httpclient.headers"].Description, "sp-httpclient-send") ||
		!strings.Contains(plain["httpclient.send"].Description, "sp-httpclient-status") {
		t.Error("missing setup, send and check links")
	}
}

func TestGuidedFeatures(t *testing.T) {
	var guided map[string]json.RawMessage
	if err := json.Unmarshal([]byte(snippetOutput(t, "--guided")), &guided); err != nil {
		t.Fatal(err)
	}
	expand := func(t *testing.T, name string) string {
		t.Helper()
		var s snippet
		if err := json.Unmarshal(guided["starter."+name], &s); err != nil {
			t.Fatal(err)
		}
		if s.Prefix != "sp-"+name || s.Scope != "cucumber,gherkin" || s.Description == "" {
			t.Fatalf("invalid starter %s", name)
		}
		path := filepath.Join(t.TempDir(), name+".feature")
		writeFile(t, path, strings.ReplaceAll(strings.Join(s.Body, "\n"), `\$`, "$")+"\n")
		return path
	}
	t.Run("health", func(t *testing.T) {
		calls := serveHealth(t, http.StatusOK)
		path := expand(t, "health")
		var out, diag strings.Builder
		if run([]string{"run", path}, &out, &diag) != 0 || out.String() != "Passed 1 scenario, 3 steps.\n" || calls.Load() != 1 {
			t.Fatalf("health completion did not verify a single GET: %s %s", out.String(), diag.String())
		}
	})
	t.Run("payment", func(t *testing.T) {
		clearOverrides(t)
		t.Chdir("../../acceptance")
		for _, name := range []string{"APP_URL", "BANK_URL", "CUSTOMER_URL"} {
			t.Setenv(name, "http://127.0.0.1:9090")
		}
		t.Setenv("PLAYGROUND_TOKEN", "demo")
		path := expand(t, "payment")
		var out, diag strings.Builder
		if run([]string{"check", path}, &out, &diag) != 0 || out.String() != "Checked 1 scenario, 8 steps.\n" {
			t.Fatalf("payment completion failed: %s %s", out.String(), diag.String())
		}
		got := passingSteps(t, path)
		var p01 []paymentStep
		for _, step := range passingSteps(t, "features/authorization.feature") {
			if step.scenario == "P01" {
				p01 = append(p01, step)
			}
		}
		if len(got) != len(p01) {
			t.Fatal("payment completion does not include the whole P01 scenario")
		}
		for i, step := range got {
			if step.Text != p01[i].Text || !reflect.DeepEqual(step.Argument, p01[i].Argument) {
				t.Fatalf("payment completion differs from P01 at step %d", i+1)
			}
		}
	})
}
