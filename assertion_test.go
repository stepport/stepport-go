package stepport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func readVectors(t *testing.T, filename string, dest any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("spec", filename))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if err := dec.Decode(dest); err != nil {
		t.Fatal(err)
	}
	if dec.Decode(new(any)) != io.EOF {
		t.Fatalf("%s: expected one JSON document", filename)
	}
}

func TestAssertionContract(t *testing.T) {
	var cases []struct {
		Name             string
		Expected, Actual any
		Options          struct {
			AllowExtraFields, UnorderedArrays, Literal bool
			NumberTolerance                            json.Number
			TimeTolerance                              string
		}
		Error             string
		ForbiddenInOutput []string
	}
	readVectors(t, "assertions.json", &cases)
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			o := tc.Options
			options := MatchOptions{AllowExtraFields: o.AllowExtraFields, UnorderedArrays: o.UnorderedArrays, NumberTolerance: o.NumberTolerance, Literal: o.Literal}
			if o.TimeTolerance != "" {
				d, err := time.ParseDuration(o.TimeTolerance)
				if err != nil {
					t.Fatal(err)
				}
				options.TimeTolerance = d
			}
			err := new(Scenario).Match(tc.Expected, tc.Actual, options)
			for _, marker := range tc.ForbiddenInOutput {
				if strings.Contains(fmt.Sprint(err), marker) {
					t.Fatal("diagnostic included sensitive data")
				}
			}
			if (err == nil) != (tc.Error == "") || err != nil && err.Error() != tc.Error {
				t.Fatalf("expected %q, got %v", tc.Error, err)
			}
		})
	}
}

func TestSelectorContract(t *testing.T) {
	var cases []struct {
		Language, Path string
		Input          any
		Namespaces     map[string]string
		Values         []any
		Invalid        bool
	}
	readVectors(t, "selectors.json", &cases)
	for _, tc := range cases {
		t.Run(tc.Path, func(t *testing.T) {
			var values []any
			var err error
			switch tc.Language {
			case "jsonpath":
				values, err = JSONPath(tc.Input, tc.Path)
			case "xpath":
				values, err = XPath(tc.Input.(string), tc.Path, tc.Namespaces)
			default:
				t.Fatal(tc.Language)
			}
			if (err != nil) != tc.Invalid || !reflect.DeepEqual(values, tc.Values) {
				t.Fatalf("wanted %#v, invalid=%t, got %#v, %v", tc.Values, tc.Invalid, values, err)
			}
		})
	}
}

func TestFixtureOptionsAndCustomMatchers(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"flexible.yaml", "strict.yaml"} {
		data := "items: ['#{number}', 1]\namount: 12.34\ncreated: '2026-01-01T00:00:00Z'\ncode: '#{paymentCode}'\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := tempFile(t, "stepport.yaml", fmt.Sprintf(`fixtures: %q
assertions:
  fixtures:
    flexible.yaml:
      allowExtraFields: true
      unorderedArrays: true
      numberTolerance: "0.01"
      timeTolerance: 2ms
`, dir))
	suite := New(WithConfig(cfg), feature(t, "Scenario: Compare\n  Then the payment is valid"))
	suite.Use(extension{"billing", func(r *Registry) error {
		r.Matcher("paymentCode", func(v any) bool { return v == "APPROVED" })
		r.Matcher("mutate", func(v any) bool {
			v.(map[string]any)["code"] = "changed"
			return true
		})
		r.Matcher("broken", func(any) bool { panic("private") })
		r.Step(Step{ID: "billing.check", Pattern: "the payment is valid", Usage: "Check a payment.", Example: "the payment is valid"}, func(ctx context.Context, a Arguments) error {
			sc, _ := FromContext(ctx)
			value := map[string]any{"amount": json.Number("12.35"), "created": "2026-01-01T00:00:00.002Z", "code": "APPROVED", "items": []any{1, 2}, "extra": true}
			if err := sc.MatchFixture("./flexible.yaml", value); err != nil {
				return err
			}
			if err := sc.MatchFixture("strict.yaml", value); err == nil || err.Error() != "$.amount: expected 12.34, got 12.35" {
				t.Errorf("options escaped their fixture: %v", err)
			}
			if err := sc.Match("#{mutate}", value, MatchOptions{}); err != nil || value["code"] != "APPROVED" {
				t.Errorf("predicate mutated input: %v", err)
			}
			if err := sc.Match("#{paymentCode}", "DECLINED", MatchOptions{}); err == nil || !strings.Contains(err.Error(), "paymentCode") {
				t.Errorf("custom predicate should reject the decision: %v", err)
			}
			if err := sc.Match([]any{"#{broken}"}, []any{true}, MatchOptions{UnorderedArrays: true}); err == nil || err.Error() != "$[0]: matcher panicked" {
				t.Error("predicate panic was ignored or leaked")
			}
			return nil
		})
		return nil
	}})
	suite.Run(t)
	if err := new(Scenario).Match("#{paymentCode}", "APPROVED", MatchOptions{}); err == nil {
		t.Error("custom matcher escaped its suite")
	}
}

func TestMatchFixtureCandidates(t *testing.T) {
	sc := newScenario(time.Now, nil)
	sc.fixtures = t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(sc.fixtures, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("filter.yaml", "code: '${token()}'\namount: '#{number}'\n")
	write("invalid.json", `"#{unknown}"`)
	write("items.json", "["+strings.Repeat("null,", 199)+"null]")
	sc.assertions.Fixtures = map[string]MatchOptions{
		"filter.yaml": {AllowExtraFields: true},
		"items.json":  {UnorderedArrays: true},
	}
	var renders int
	sc.functions = map[string]func(*Scenario) (any, error){
		"token": func(*Scenario) (any, error) {
			renders++
			return "#{ignore}", nil
		},
	}
	match := map[string]any{"code": "#{ignore}", "amount": 1, "extra": true}
	different := map[string]any{"code": "other", "amount": 1}
	got, err := sc.MatchFixtureCandidates("./filter.yaml", []any{different, match, nil, match})
	if !reflect.DeepEqual(got, []int{1, 3}) || renders != 1 || err != nil {
		t.Fatalf("indices %v, rendered %d times, error %v", got, renders, err)
	}
	if got, err := sc.MatchFixtureCandidates("filter.yaml", []any{different}); len(got) != 0 || err != nil {
		t.Fatalf("ordinary mismatch returned %v, %v", got, err)
	}
	items := make([]any, 200)
	for _, tc := range []struct {
		name       string
		candidates []any
	}{
		{"invalid.json", nil},
		{"filter.yaml", []any{match, make(chan int)}},
		{"items.json", []any{items, items}}, // The pair budget spans the entire selection.
	} {
		if got, err := sc.MatchFixtureCandidates(tc.name, tc.candidates); err == nil || got != nil {
			t.Errorf("%s: expected failure without partial matches, got %v, %v", tc.name, got, err)
		}
	}
}

func TestPrepareFixture(t *testing.T) {
	sc := newScenario(time.Now, nil)
	sc.fixtures = t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(sc.fixtures, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("code.yaml", "code: '${token()}'")
	write("bad.json", `"#{unknown}"`)
	write("label.txt", "ready")
	write("items.json", "["+strings.Repeat("null,", 199)+"null]")
	sc.assertions.Fixtures = map[string]MatchOptions{
		"code.yaml":  {AllowExtraFields: true},
		"items.json": {UnorderedArrays: true},
	}
	var renders int
	sc.functions = map[string]func(*Scenario) (any, error){
		"token": func(*Scenario) (any, error) {
			renders++
			return "#{ignore}", nil
		},
	}
	for _, file := range []string{"missing.txt", "missing.json", "bad.json", "bad.xml"} {
		if test, err := sc.PrepareFixture(file); err == nil || test != nil {
			t.Errorf("%s: invalid expectation accepted", file)
		}
	}
	for _, tc := range []struct {
		file                     string
		mismatch, match, invalid any
	}{
		{"code.yaml", map[string]any{"code": "other"}, map[string]any{"code": "#{ignore}", "extra": true}, make(chan int)},
		{"label.txt", "other", "ready", []byte("ready")},
		{"items.json", []any{}, make([]any, 200), math.Inf(1)},
	} {
		test, err := sc.PrepareFixture(tc.file)
		if err != nil {
			t.Fatal(err)
		}
		write(tc.file, "changed")
		for range 2 {
			if ok, err := test(tc.mismatch); ok || err != nil {
				t.Fatalf("%s: mismatch returned %v, %v", tc.file, ok, err)
			}
			if ok, err := test(tc.match); !ok || err != nil {
				t.Fatalf("%s: match returned %v, %v", tc.file, ok, err)
			}
			if ok, err := test(tc.invalid); ok || err == nil {
				t.Fatalf("%s: invalid data treated as an ordinary difference", tc.file)
			}
		}
	}
	if renders != 1 {
		t.Errorf("expected one render, got %d", renders)
	}
}

func TestAssertionValidation(t *testing.T) {
	for _, tc := range []struct{ yaml, want string }{
		{"a.json: {numberTolerance: '-1'}", "nonnegative"},
		{"a.json: {numberTolerance: '1/3'}", "invalid JSON number"},
		{"a.json: {timeTolerance: -1s}", "nonnegative"},
		{"a.json: {timeTolerance: tomorrow}", "duration"},
		{"a.json: {allowExtraFields: yes}", "bool"},
		{"a.json: {numbers: true}", "unknown field"},
		{"../a.json: {}", "relative"},
		{"a.xml: {}", "JSON or YAML"},
	} {
		cfg := tempFile(t, "stepport.yaml", "assertions:\n  fixtures:\n    "+tc.yaml+"\n")
		err := New(WithConfig(cfg)).Validate()
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
			t.Errorf("%s: want %s, got %v", tc.yaml, tc.want, err)
		}
	}
	for _, name := range []string{"uuid", "datetime", "number", "string", "object", "array", "null", "boolean", "notNull", "ignore", "absent", "regex", "bad-name", "", "twice", "nil"} {
		s := New()
		s.Use(extension{"check", func(r *Registry) error {
			valid := func(any) bool { return true }
			switch name {
			case "twice":
				r.Matcher(name, valid)
			case "nil":
				valid = nil
			}
			r.Matcher(name, valid)
			return nil
		}})
		if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "matcher") {
			t.Errorf("accepted invalid registration %q: %v", name, err)
		}
	}
	sc := new(Scenario)
	for _, v := range []any{math.Inf(1), json.Number(""), make(chan int)} {
		if sc.Match(v, nil, MatchOptions{}) == nil || sc.Match("#{ignore}", v, MatchOptions{}) == nil {
			t.Errorf("accepted unsupported value %T", v)
		}
	}
}

func TestFixtureMatcherBoundaries(t *testing.T) {
	const file = `{"nested":"${untrusted}","code":"#{${name}}","source":"${env.MARKER}"}`
	t.Setenv("MARKER", "#{string}")
	sc := newScenario(time.Now, nil)
	sc.fixtures = filepath.Dir(tempFile(t, "body.json", file))
	nested := []any{map[string]any{"v": "#{absent}"}}
	if err := sc.Set("untrusted", nested); err != nil {
		t.Fatal(err)
	}
	if err := sc.Set("name", "ignore"); err != nil {
		t.Fatal(err)
	}
	value := map[string]any{"nested": nested, "code": "#{ignore}", "source": "#{string}"}
	if err := sc.MatchFixture("body.json", value); err != nil {
		t.Fatal(err)
	}
	for key, bad := range map[string]any{"nested": []any{map[string]any{}}, "code": true, "source": "anything"} {
		old := value[key]
		value[key] = bad
		if err := sc.MatchFixture("body.json", value); err == nil || !strings.HasPrefix(err.Error(), "$."+key) {
			t.Errorf("treated a resolved value as a matcher for %s: %v", key, err)
		}
		value[key] = old
	}
	if err := sc.MatchFixture("../body.json", nil); err == nil {
		t.Error("accepted escaping fixture")
	}
	t.Setenv("PRIVATE_NUMBER", "923451")
	if _, err := sc.Interpolate("${env.PRIVATE_NUMBER}"); err != nil {
		t.Fatal(err)
	}
	err := sc.Match(923451, 0, MatchOptions{})
	if err == nil || !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "923451") {
		t.Error("failed to mask a resolved environment value")
	}
}
