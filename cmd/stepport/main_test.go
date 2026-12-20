package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
)

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"check", "-h"}, {"run", "--help"}, {"snippets", "-h"}, {"snippets", "--help"}} {
		var out, diag strings.Builder
		if run(args, &out, &diag) != 0 || out.String() != usage || diag.Len() != 0 {
			t.Errorf("unexpected help for %v", args)
		}
	}
	for _, args := range [][]string{
		nil, {"unknown"}, {"run", "--tags", "@A,"}, {"check", "--secret=private"}, {"check", "--config="},
		{"check", "--tags"}, {"check", "--tags="}, {"check", "--tags", "@P01,"},
		{"check", "--tags", "@P01 && @"}, {"check", "--tags", "~"},
		{"check", "--tags", "@A or @B"}, {"check", "--tags", "&& @P01"},
		{"snippets", "private.feature"}, {"snippets", "--config", "private.yaml"}, {"snippets", "--tags=@private"},
		{"run", "--format"}, {"run", "--format="}, {"run", "--format=private"},
		{"check", "--format", "junit"}, {"snippets", "--format", "junit"},
		{"check", "--details"}, {"run", "--strict"}, {"steps", "--guided"}, {"snippets", "--details"},
	} {
		var out, diag strings.Builder
		if run(args, &out, &diag) != 2 || out.Len() != 0 || diag.String() != usage {
			t.Errorf("expected usage error for %v, got %q %q", args, out.String(), diag.String())
		}
	}
}

func TestCheckSelection(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "stepport.yaml", "{}")
	writeFile(t, "outline.feature", `Feature: Response
  Background:
    When I send an HTTP request to "health"
  @fast
  Scenario Outline: Status
    Then the HTTP response status should be <status>
    Examples:
      | status |
      | 200    |
      | 204    |
  @expected-failure
  Scenario: Unknown
    Given an undefined private step
`)
	writeFile(t, "other.feature", `Feature: Context
  @other
  Scenario: Identity
    Given I generate a UUID as "customerId"
`)
	for _, args := range [][]string{
		{"check", "outline.feature", "other.feature"},
		{"check", "--tags", "@fast,@other", "."},
		{"check", "--tags", "fast,other", "."},
	} {
		var out, diag strings.Builder
		if run(args, &out, &diag) != 0 || out.String() != "Checked 3 scenarios, 5 steps.\n" || diag.Len() != 0 {
			t.Errorf("unexpected selection for %v: %q %q", args, out.String(), diag.String())
		}
	}
	var out, diag strings.Builder
	code := run([]string{"check", "--tags", "@expected-failure", "."}, &out, &diag)
	if code != 1 || out.Len() != 0 || !strings.Contains(diag.String(), "outline.feature:13:") || strings.Contains(diag.String(), "private") {
		t.Fatalf("expected safe step location, got %d %q %q", code, out.String(), diag.String())
	}
}

func TestCheckFailures(t *testing.T) {
	clearOverrides(t)
	const valid = "Feature: Payment\n  Scenario: Request\n    "
	for _, tc := range []struct{ name, config, feature, want string }{
		{"invalid YAML", "httpclient: [private", valid, "valid YAML"},
		{"bad URL", "httpclient: {baseURL: 'https://user:private@localhost'}", valid, "baseURL"},
		{"invalid Gherkin", "{}", "private input", "input.feature:1:1: invalid Gherkin"},
		{"no scenarios", "{}", "Feature: Empty", "no scenarios selected"},
		{"no steps", "{}", valid, "scenario has no steps"},
		{"unknown step", "{}", valid + "Given private", "input.feature:3:"},
		{"Go-only PostgreSQL extension", "{}", valid + `Then the PostgreSQL query "paymentByCustomer" should return one row using "postgresql/payment.json"`, "undefined step"},
		{"table missing", "{}", valid + "Given I set the HTTP request headers", "Data Table"},
		{"no rows", "{}", valid + "Given I set the HTTP request cookies\n      | name | value |", "Data Table"},
		{"wrong columns", "{}", valid + "Given I set the HTTP request query parameters\n      | value | name |\n      | private | k |", "columns"},
		{"missing doc", "{}", valid + `When I send an HTTP request to "private" with body`, "Doc String"},
		{"missing media type", "{}", valid + "Given the HTTP mock \"bank\" is enabled with response\n      \"\"\"\n      private\n      \"\"\"", "media type"},
		{"unsupported request type", "{}", valid + "When I send an HTTP request to \"health\" with body\n      \"\"\"csv\n      private\n      \"\"\"", "unsupported Doc String"},
		{"invalid mock type", "{}", valid + "Given the HTTP mock \"bank\" is enabled with definition\n      \"\"\"xml\n      private\n      \"\"\"", "JSON or YAML"},
		{"unexpected argument", "{}", valid + "Then the HTTP response status should be 200\n      | private |", "does not accept"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			writeFile(t, "stepport.yaml", tc.config)
			writeFile(t, "input.feature", tc.feature)
			var out, diag strings.Builder
			code := run([]string{"check", "input.feature"}, &out, &diag)
			if code != 1 || out.Len() != 0 || !strings.Contains(diag.String(), tc.want) || strings.Contains(diag.String(), "private") {
				t.Fatalf("expected %q without input data, got %d %q %q", tc.want, code, out.String(), diag.String())
			}
		})
	}
}

// Check every registered example against the portable argument contract.
// The installed binary must work without access to the repository's spec/.
func TestArgumentContract(t *testing.T) {
	data, err := os.ReadFile("../../spec/steps.json")
	if err != nil {
		t.Fatal(err)
	}
	var forms []struct{ ID, Argument string }
	if err := json.Unmarshal(data, &forms); err != nil {
		t.Fatal(err)
	}
	suite := stepport.New()
	suite.Use(httpclient.New(), httpmock.New())
	catalogue, err := suite.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	if len(catalogue) != len(forms) {
		t.Fatal("step catalogue and spec differ in size")
	}
	examples := make(map[string]string)
	for _, form := range catalogue {
		examples[form.ID] = form.Example
	}
	for _, form := range forms {
		step := &godog.Step{Text: examples[form.ID]}
		_, err := checkStep(suite, step, false)
		if (err == nil) != (form.Argument == "") {
			t.Errorf("%s without argument, expected %q, got %v", form.ID, form.Argument, err)
		}
	}
}
