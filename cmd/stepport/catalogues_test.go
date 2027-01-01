package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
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
		for _, bad := range []string{"", "PRIVATE", "redis,", "postgresql,postgresql", "sample", "RabbitMQ", "rabbitmq-review", "S3", "s3-review", "s3,s3", "s3,PRIVATE", "s3,"} {
			strictRun(t, 2, "Usage:", command, "--catalogue="+bad)
		}
		strictRun(t, 2, "Usage:", command, "--catalogue", "redis", "--catalogue", "redis")
		strictRun(t, 2, "Usage:", command, "--catalogue", "rabbitmq,redis", "--catalogue=rabbitmq")
		strictRun(t, 2, "Usage:", command, "--catalogue", "s3,postgresql", "--catalogue=s3")
		strictRun(t, 2, "Usage:", command, "--catalogue")
	}
	strictRun(t, 2, "Usage:", "run", "--catalogue", "redis")
	strictRun(t, 2, "Usage:", "run", "--catalogue", "rabbitmq")
	strictRun(t, 2, "Usage:", "run", "--catalogue", "s3")
	strictRun(t, 1, "no matching built-in", "steps", "--family", "objects")
	strictRun(t, 0, "s3.New", "steps", "--family", "objects", "--catalogue", "s3")
	strictRun(t, 0, "at this instant", "steps", "--catalogue", "s3", "aws", "absent")
	strictRun(t, 0, "s3.match", "steps", "--catalogue", "s3", "aws", "metadata")
	strictRun(t, 0, "s3.waitMatch", "steps", "--catalogue", "s3", "aws", "wait", "publication")
	strictRun(t, 0, "s3.capture", "steps", "--catalogue", "s3", "aws", "save", "field")
	for term, id := range map[string]string{
		"GetObject": "s3.present", "NoSuchKey": "s3.absent", "digest": "s3.match",
		"sp-objects-waitMatch": "s3.waitMatch", "JSONPath": "s3.capture",
	} {
		strictRun(t, 0, id, "steps", "--catalogue", "s3", "aws", term)
	}
	strictRun(t, 0, "sp-s3-capture or sp-objects-capture", "steps", "--catalogue=s3", "--id", "s3.capture")
	strictRun(t, 1, "no matching built-in", "steps", "--family", "messaging")
	strictRun(t, 0, "read-only", "steps", "--family", "messaging", "--catalogue", "rabbitmq")
	strictRun(t, 0, "rabbitmq.send", "steps", "--catalogue", "rabbitmq", "amqp", "command")
	strictRun(t, 1, "no matching built-in", "steps", "--family", "cache")
	strictRun(t, 1, "no matching steps", "steps", "--catalogue", "redis", "--family", "query")
	strictRun(t, 0, "redis.waitMatch", "steps", "--catalogue", "redis", "cache", "wait", "json")
	strictRun(t, 0, "postgresql.rows", "steps", "--family", "query", "--catalogue=postgresql")
	for _, args := range [][]string{{"steps"}, {"snippets"}, {"snippets", "--guided"}} {
		var a, b, diag strings.Builder
		if run(append(args, "--catalogue=redis,rabbitmq,s3,postgresql"), &a, &diag) != 0 ||
			run(append(args, "--catalogue", "s3,postgresql", "--catalogue", "redis", "--catalogue=rabbitmq"), &b, &diag) != 0 ||
			diag.Len() != 0 || a.String() != b.String() || strings.Contains(a.String(), "PRIVATE") {
			t.Fatalf("unstable or configuration-dependent output for %v: %s", args, diag.String())
		}
	}
}

func TestCatalogueExamples(t *testing.T) {
	available := optionalCatalogues()
	data, err := os.ReadFile("../../spec/optional-catalogues.json")
	if err != nil {
		t.Fatal(err)
	}
	var owners catalogues
	if err := json.Unmarshal(data, &owners); err != nil {
		t.Fatal(err)
	}
	installed := slices.Sorted(maps.Keys(available))
	if !slices.Equal(owners, installed) {
		t.Fatalf("expected portable catalogues %v, got %v", installed, owners)
	}
	for _, owner := range owners {
		contract, err := os.ReadFile("../../spec/" + owner + ".json")
		if err != nil || string(contract) != available[owner].contract {
			t.Fatalf("%s: offline grammar differs from the design checks: %v", owner, err)
		}
	}
	suite := builtinSuite()
	if _, err := owners.install(suite, available); err != nil {
		t.Fatal(err)
	}
	var defaults map[string]json.RawMessage
	if err := json.Unmarshal([]byte(snippetOutput(t)), &defaults); err != nil || len(defaults) != 99 {
		t.Fatal("unexpected default snippets", err)
	}
	for _, tc := range []struct {
		owner, family string
		count         int
	}{{"redis", "cache", 8}, {"postgresql", "query", 4}, {"rabbitmq", "messaging", 5}, {"s3", "objects", 5}} {
		steps := passingSteps(t, "../../acceptance/"+tc.owner+"/features")
		var contract cataloguetest.Contract
		if err := json.Unmarshal([]byte(available[tc.owner].contract), &contract); err != nil {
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

func TestNonStorageCatalogue(t *testing.T) {
	clearOverrides(t)
	t.Chdir(t.TempDir())
	writeFile(t, "stepport.yaml", "{}")
	for _, name := range []string{"sample", "rabbitmq", "s3", "unknown"} {
		if spec.StorageCatalogue(name) != "" {
			t.Fatalf("%s is not a storage catalogue", name)
		}
	}
	// A test-only, slot-only check. Its numeric argument is deliberately
	// invalid as a storage name. Only this owner's check may interpret it.
	available := optionalCatalogues()
	available["sample"] = catalogueDefinition{
		contract: `{
			"step":{"id":"sample.one","pattern":"sample {int}","example":"sample 1"},
			"stepCases":[{"text":"sample 1","expected":"sample.one"}]
		}`,
		family:  stepFamily{ID: "example"},
		purpose: map[string]string{"sample.one": "Check a number."},
		check: func(_ *strictChecker, id string, values []string) strictIssue {
			if id != "sample.one" || !slices.Equal(values, []string{"1"}) {
				t.Fatalf("unexpected sample values for %s: %v", id, values)
			}
			return strictIssue{message: "sample requires execution", deferred: true}
		},
	}
	// Future owners must explicitly provide their own validation policy.
	incomplete := available["sample"]
	incomplete.check = nil
	if _, _, err := incomplete.read("sample"); err == nil {
		t.Fatal("accepted a catalogue without an offline check")
	}
	for _, selection := range []string{"sample", "sample,redis,postgresql", "postgresql,sample,redis"} {
		var owners catalogues
		if err := owners.addFrom(selection, available); err != nil {
			t.Fatal(err)
		}
		suite := builtinSuite()
		families, err := owners.install(suite, available)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"example"}
		if len(owners) > 1 {
			want = []string{"query", "cache", "example"}
		}
		var got []string
		for _, family := range families {
			got = append(got, family.ID)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("family order %v, want %v", got, want)
		}
		checker, err := newStrictChecker("stepport.yaml", suite, available)
		if err != nil {
			t.Fatal(err)
		}
		step := &godog.Step{Text: "sample 1"}
		id, err := checkStep(suite, step, true)
		if err != nil || id != "sample.one" {
			t.Fatalf("sample match = %q, %v", id, err)
		}
		if issue := checker.check(id, step); !issue.deferred || issue.message != "sample requires execution" {
			t.Fatalf("wrong check for %v: %+v", owners, issue)
		}
	}
}

func TestS3StepIndex(t *testing.T) {
	suite := builtinSuite()
	if _, err := (catalogues{"s3"}).install(suite, optionalCatalogues()); err != nil {
		t.Fatal(err)
	}
	// Each row names every passing scenario that uses this exact example.
	type example struct{ id, text, file string }
	scenarios := make(map[example][]string)
	for _, step := range passingSteps(t, "../../acceptance/s3/features") {
		form, err := suite.Match(step.Text)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(form.ID, "s3.") {
			continue
		}
		if step.Argument != nil {
			t.Fatalf("%s: the index cannot omit a step argument", form.ID)
		}
		key := example{form.ID, step.Text, step.file}
		if !slices.Contains(scenarios[key], step.scenario) {
			scenarios[key] = append(scenarios[key], step.scenario)
		}
	}
	var want []string
	for ex, ids := range scenarios {
		want = append(want, fmt.Sprintf("| `%s` | `%s` | [%s](../../acceptance/s3/features/%s) |",
			ex.id, ex.text, strings.Join(ids, ", "), ex.file))
	}
	slices.Sort(want)
	for _, lang := range []string{"en", "pt-BR"} {
		data, err := os.ReadFile("../../docs/" + lang + "/steps.md")
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for line := range strings.Lines(string(data)) {
			if strings.HasPrefix(line, "| `s3.") {
				got = append(got, strings.TrimSpace(line))
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: expected S3 index rows:\n%s", lang, strings.Join(want, "\n"))
		}
	}
}

func TestCatalogueCompletions(t *testing.T) {
	guide, err := loadGuide("s3")
	if err != nil {
		t.Fatal(err)
	}
	family := &guide.families[len(guide.families)-1]
	for _, id := range []string{"s3", "reports"} {
		family.ID = id
		if err := guide.validateCompletions(); err == nil {
			t.Fatalf("accepted a conflicting S3 family or completion %s", id)
		}
	}
}

func TestCatalogueConflicts(t *testing.T) {
	def := optionalCatalogues()["redis"]
	def.contract = strings.Replace(def.contract, "redis.present", "redis.absent", 1)
	if _, _, err := def.read("redis"); err == nil {
		t.Fatal("accepted a duplicate ID")
	}
	for _, id := range []string{"s3.absent", "redis.present"} {
		s3 := optionalCatalogues()["s3"]
		s3.contract = strings.Replace(s3.contract, "s3.present", id, 1)
		if _, _, err := s3.read("s3"); err == nil {
			t.Fatalf("accepted a conflicting S3 ID %s", id)
		}
	}
	suite := builtinSuite()
	if _, err := (catalogues{"rabbitmq", "s3"}).install(suite, optionalCatalogues()); err != nil {
		t.Fatal(err)
	}
	const text = `I generate a UUID as "PRIVATE"`
	const observer = `I start the RabbitMQ observer "PRIVATE"`
	const object = `the S3 object "PRIVATE" should be absent`
	suite.Use(offlineCatalogue{owner: "custom", forms: []stepport.Step{
		{ID: "custom.other", Pattern: text, Example: text, Usage: "Overlap."},
		{ID: "custom.observe", Pattern: observer, Example: observer, Usage: "Overlap."},
		{ID: "custom.object", Pattern: object, Example: object, Usage: "Overlap."},
	}})
	if _, err := suite.Catalogue(); err != nil {
		t.Fatal(err)
	}
	for _, candidate := range []string{text, observer, object} {
		if _, err := checkStep(suite, &godog.Step{Text: candidate}, true); err == nil || err.Error() != "ambiguous step in the selected catalogues" {
			t.Fatalf("expected redacted ambiguity, got %v", err)
		}
	}
}

func TestCatalogueChecks(t *testing.T) {
	clearOverrides(t)
	for _, key := range []string{"APP_URL", "CUSTOMER_URL", "BANK_URL"} {
		// Strict mode distinguishes observed providers by their canonical URLs.
		t.Setenv(key, "http://127.0.0.1:1/"+key)
	}
	t.Setenv("PLAYGROUND_TOKEN", "PRIVATE")
	for owner, want := range map[string]string{
		"redis":      "Checked 6 scenarios, 173 steps.",
		"postgresql": "Checked 4 scenarios, 98 steps.",
		"rabbitmq":   "Checked 13 scenarios, 382 steps.",
		"s3":         "Checked 7 scenarios, 168 steps.",
	} {
		t.Run(owner, func(t *testing.T) {
			t.Chdir("../../acceptance/" + owner)
			for _, args := range [][]string{{"check", "--catalogue", owner}, {"check", "--strict", "--catalogue", "redis,postgresql,rabbitmq,s3"}} {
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

func TestS3OfflineChecks(t *testing.T) {
	clearOverrides(t)
	t.Chdir(t.TempDir())
	writeFile(t, "stepport.yaml", "{}")
	for _, state := range []string{"present", "absent"} {
		for _, args := range [][]string{{"check", "--catalogue", "s3"}, {"check", "--strict", "--catalogue=s3"}} {
			check := func(name, extra string, code int, want string) {
				t.Helper()
				writeFile(t, "object.feature", "Feature: PRIVATE\n  Scenario: PRIVATE\n    Then the S3 object \""+name+"\" should be "+state+extra+"\n")
				strictRun(t, code, "s3."+state+want, append(args, "object.feature")...)
			}
			for _, name := range []string{"_", "PRIVATE", "_" + strings.Repeat("1", 62)} {
				check(name, "", 0, ": deferred: run the registered Go suite")
			}
			for _, name := range []string{"s3://PRIVATE/key", "PRIVATE.json", "1PRIVATE", "${PRIVATE}", strings.Repeat("a", 64)} {
				check(name, "", 1, ": expected an S3 binding name")
			}
			for _, extra := range []string{"\n      | PRIVATE |", "\n      \"\"\"\n      PRIVATE\n      \"\"\""} {
				check("report", extra, 1, " does not accept a Data Table or Doc String")
			}
		}
	}
}
