package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/cataloguetest"
	"github.com/stepport/stepport-go/spec"
)

func TestCatalogueSelection(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "stepport.yaml", "httpclient: [PRIVATE")
	t.Setenv("STEPPORT_HTTPCLIENT__BASEURL", "PRIVATE")
	for _, command := range []string{"steps", "snippets", "check"} {
		for _, bad := range []string{"", "PRIVATE", "redis,", "postgresql,postgresql"} {
			strictRun(t, 2, "Usage:", command, "--catalogue="+bad)
		}
		strictRun(t, 2, "Usage:", command, "--catalogue", "redis", "--catalogue", "redis")
		strictRun(t, 2, "Usage:", command, "--catalogue")
	}
	strictRun(t, 2, "Usage:", "run", "--catalogue", "redis")
	strictRun(t, 1, "no matching built-in", "steps", "--family", "cache")
	strictRun(t, 1, "no matching steps", "steps", "--catalogue", "redis", "--family", "query")
	strictRun(t, 0, "redis.waitMatch", "steps", "--catalogue", "redis", "cache", "wait", "json")
	strictRun(t, 0, "postgresql.rows", "steps", "--family", "query", "--catalogue=postgresql")
	for _, args := range [][]string{{"steps"}, {"snippets"}, {"snippets", "--guided"}} {
		var a, b, diag strings.Builder
		if run(append(args, "--catalogue=redis,postgresql"), &a, &diag) != 0 ||
			run(append(args, "--catalogue", "postgresql", "--catalogue", "redis"), &b, &diag) != 0 ||
			diag.Len() != 0 || a.String() != b.String() || strings.Contains(a.String(), "PRIVATE") {
			t.Fatalf("unstable or configuration-dependent output for %v: %s", args, diag.String())
		}
	}
}

func TestCatalogueExamples(t *testing.T) {
	suite := builtinSuite()
	if _, err := (catalogues{"postgresql", "redis"}).install(suite); err != nil {
		t.Fatal(err)
	}
	var defaults map[string]json.RawMessage
	if err := json.Unmarshal([]byte(snippetOutput(t)), &defaults); err != nil || len(defaults) != 99 {
		t.Fatal("unexpected default snippets", err)
	}
	for _, tc := range []struct {
		owner, family string
		count         int
	}{{"redis", "cache", 8}, {"postgresql", "query", 4}} {
		steps := passingSteps(t, "../../acceptance/"+tc.owner+"/features")
		var contract cataloguetest.Contract
		if err := json.Unmarshal([]byte(spec.StorageCatalogue(tc.owner)), &contract); err != nil {
			t.Fatal(err)
		}
		var plain, guided map[string]json.RawMessage
		if err := json.Unmarshal([]byte(snippetOutput(t, "--catalogue", tc.owner)), &plain); err != nil || len(plain) != 99+tc.count {
			t.Fatal(tc.owner, err)
		}
		if err := json.Unmarshal([]byte(snippetOutput(t, "--catalogue", tc.owner, "--guided")), &guided); err != nil || len(guided) != 101+tc.count {
			t.Fatal(tc.owner, err)
		}
		for id, entry := range defaults {
			if string(plain[id]) != string(entry) {
				t.Fatalf("%s changed with %s", id, tc.owner)
			}
		}
		for _, f := range contract.Forms() {
			var s snippet
			var g struct{ Prefix, Body []string }
			if err := json.Unmarshal(plain[f.ID], &s); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(guided[f.ID], &g); err != nil {
				t.Fatal(err)
			}
			alias := "sp-" + tc.family + "-" + strings.TrimPrefix(f.ID, tc.owner+".")
			if s.Prefix != snippetPrefix(f.ID) || !slices.Equal(g.Prefix, []string{s.Prefix, alias}) ||
				!slices.Equal(s.Body, g.Body) || !strings.Contains(s.Description, "registered Go suite") ||
				expandSnippet(t, f.ID, strings.Join(s.Body, "\n")) != f.Example {
				t.Fatalf("%s: invalid editor defaults", f.ID)
			}
			strictRun(t, 0, f.Example, "steps", "--catalogue", tc.owner, "--id", f.ID)
			if !slices.ContainsFunc(steps, func(p paymentStep) bool {
				match, err := f.ExampleMatch(p.Step)
				return err == nil && match && p.scenario != ""
			}) {
				t.Fatalf("%s: no successful scenario contains this example", f.ID)
			}
		}
		for _, c := range contract.StepCases {
			form, err := suite.Match(c.Text)
			if errors.Is(err, stepport.ErrUndefined) && c.Expected == "undefined" {
				continue
			}
			if err != nil || form.ID != c.Expected {
				t.Fatalf("%s: expected %s, got %s (%v)", tc.owner, c.Expected, form.ID, err)
			}
		}
	}
}

func TestCatalogueConflicts(t *testing.T) {
	data := strings.Replace(spec.StorageCatalogue("redis"), "redis.present", "redis.absent", 1)
	if _, _, err := readCatalogue("redis", data, storageGuides()["redis"]); err == nil {
		t.Fatal("accepted a duplicate ID")
	}
	suite := builtinSuite()
	const text = `I generate a UUID as "PRIVATE"`
	suite.Use(offlineCatalogue{owner: "redis", forms: []stepport.Step{{ID: "redis.other", Pattern: text, Example: text, Usage: "Overlap."}}})
	if _, err := suite.Catalogue(); err != nil {
		t.Fatal(err)
	}
	if _, err := checkStep(suite, &godog.Step{Text: text}, true); err == nil || err.Error() != "ambiguous step in the selected catalogues" {
		t.Fatalf("expected redacted ambiguity, got %v", err)
	}
}

func TestCatalogueChecks(t *testing.T) {
	clearOverrides(t)
	for _, key := range []string{"APP_URL", "CUSTOMER_URL", "BANK_URL"} {
		t.Setenv(key, "http://127.0.0.1:1")
	}
	t.Setenv("PLAYGROUND_TOKEN", "PRIVATE")
	for owner, want := range map[string]string{"redis": "Checked 6 scenarios, 173 steps.", "postgresql": "Checked 4 scenarios, 98 steps."} {
		t.Run(owner, func(t *testing.T) {
			t.Chdir("../../acceptance/" + owner)
			for _, args := range [][]string{{"check", "--catalogue", owner}, {"check", "--strict", "--catalogue", "redis,postgresql"}} {
				diag := strictRun(t, 0, want, args...)
				if !strings.Contains(diag, ": "+owner+".") || !strings.Contains(diag, "deferred: run the registered Go suite") {
					t.Fatal("missing runtime guidance")
				}
			}
		})
	}
	t.Chdir(t.TempDir())
	writeFile(t, "stepport.yaml", "{}")
	writeFile(t, "item.feature", `Feature: PRIVATE
  @only
  Scenario: PRIVATE
    Then the Redis record "item" for "PRIVATE" should be present
  @bad
  Scenario Outline: PRIVATE
    Then the Redis record "item" for "PRIVATE" should be absent within "<limit>"
    Examples:
      | limit   |
      | PRIVATE |
  @extra
  Scenario: PRIVATE
    Then the Redis record "item" for "PRIVATE" should be present
      | PRIVATE |
`)
	for _, args := range [][]string{{"check", "--catalogue", "redis"}, {"check", "--strict", "--catalogue=redis"}} {
		check := func(tag string, code int, want string) {
			strictRun(t, code, want, append(args, "--tags", tag, "item.feature")...)
		}
		check("@only", 0, "item.feature:4: redis.present: deferred:")
		check("@bad", 1, "redis.waitAbsent: expected a positive storage wait duration")
		check("@extra", 1, "does not accept a Data Table or Doc String")
		check("@missing", 1, "no scenarios selected")
	}
	strictRun(t, 1, "undefined step", "check", "--catalogue", "postgresql", "item.feature")
}
