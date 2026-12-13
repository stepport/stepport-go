package stepport

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

type resourceCase struct {
	Name, File, MediaType, Format, Source, Clock, RandomHex, Error string
	Values                                                         map[string]any
	Environment                                                    map[string]string
	Template, Expected                                             any
}

func TestResourceContracts(t *testing.T) {
	for _, path := range []string{"spec/resources.json", "spec/templates.json"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var cases []resourceCase
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&cases); err != nil || len(cases) == 0 {
			t.Fatalf("%s: invalid corpus: %v", path, err)
		}
		for _, tc := range cases {
			t.Run(tc.Name, func(t *testing.T) {
				for k, v := range tc.Environment {
					t.Setenv(k, v)
				}
				seed, err := hex.DecodeString(tc.RandomHex)
				if err != nil {
					t.Fatal(err)
				}
				var now time.Time
				if tc.Clock != "" {
					now, err = time.Parse(time.RFC3339Nano, tc.Clock)
					if err != nil {
						t.Fatal(err)
					}
				}
				s := newScenario(func() time.Time { return now }, bytes.NewReader(seed))
				for k, v := range tc.Values {
					if err := s.Set(k, v); err != nil {
						t.Fatal(err)
					}
				}
				if tc.File == "" {
					got, err := s.Render(tc.Template)
					tc.check(t, Resource{Value: got}, err)
					return
				}
				s.fixtures = t.TempDir()
				if err := os.WriteFile(filepath.Join(s.fixtures, tc.File), []byte(tc.Source), 0600); err != nil {
					t.Fatal(err)
				}
				file, err := s.Load(tc.File)
				tc.check(t, file, err)
				doc, err := s.Inline(Arguments{DocString: &godog.DocString{MediaType: tc.MediaType, Content: tc.Source}})
				tc.check(t, doc, err)
			})
		}
	}
}

func (tc resourceCase) check(t *testing.T, got Resource, err error) {
	t.Helper()
	if tc.Error != "" {
		fragment := map[string]string{
			"duplicate_key": "duplicate", "non_json_number": "JSON number", "undeclared_prefix": "undeclared prefix",
			"unsupported_format": "unsupported resource", "missing_reference": "missing field", "not_scalar": "scalar",
			"empty_key": "empty resolved", "unknown_function": "unknown template function", "unclosed_placeholder": "unclosed",
		}[tc.Error]
		if fragment == "" || err == nil || !strings.Contains(err.Error(), fragment) {
			t.Errorf("expected %s, got %v", tc.Error, err)
		}
		return
	}
	if err != nil || got.Format != tc.Format || !reflect.DeepEqual(got.Value, tc.Expected) {
		t.Errorf("expected %s %#v, got %#v, %v", tc.Format, tc.Expected, got, err)
	}
}

func TestResourceDiagnostics(t *testing.T) {
	s := newScenario(time.Now, nil)
	s.fixtures = t.TempDir()
	for _, name := range []string{"sub/../x.txt", "C:/absolute.json", `..\x.json`, "."} {
		if _, err := s.Load(name); err == nil || !strings.Contains(err.Error(), "fixture") {
			t.Errorf("invalid path %q: %v", name, err)
		}
	}
	for _, args := range []Arguments{{}, {DocString: &godog.DocString{}, Table: &godog.Table{}}, {Table: &godog.Table{}}} {
		if _, err := s.Inline(args); err == nil {
			t.Error("invalid inline resource accepted")
		}
	}
	for _, body := range []string{"\xff", strings.Repeat("x", 1<<20+1)} {
		if _, err := s.Inline(Arguments{DocString: &godog.DocString{Content: body}}); err == nil {
			t.Error("invalid text accepted")
		}
	}
	if text, err := s.Inline(Arguments{DocString: &godog.DocString{Content: "$${a}"}}); err != nil || text.Format != "text" || text.Value != "${a}" {
		t.Errorf("unlabelled Doc String: %v %v", text, err)
	}
}

func TestFunctionsAndTable(t *testing.T) {
	suite := New(feature(t, `Scenario: load an ordered table
  Given I read the rows
    | label | value      |
    | same  | 001        |
    | same  | ${price()} |
    | same  | ${nil()}   |`))
	suite.Use(extension{"tables", func(r *Registry) error {
		r.Function("price", func(s *Scenario) (any, error) { return s.Render("${order.amount}") })
		r.Function("nil", func(*Scenario) (any, error) { return nil, nil })
		r.Step(Step{ID: "tables.read", Pattern: "I read the rows", Example: "I read the rows", Usage: "Read typed cells."}, func(ctx context.Context, args Arguments) error {
			sc, _ := FromContext(ctx)
			if err := sc.Set("order", map[string]any{"amount": json.Number("1.50")}); err != nil {
				return err
			}
			table, err := sc.Inline(args)
			if err != nil {
				return err
			}
			want := []any{
				map[string]any{"label": "same", "value": "001"},
				map[string]any{"label": "same", "value": json.Number("1.50")},
				map[string]any{"label": "same", "value": nil},
			}
			if table.Format != "table" || !reflect.DeepEqual(table.Value, want) {
				t.Errorf("unexpected rows: %+v", table)
			}
			return nil
		})
		return nil
	}})
	suite.Run(t)
}

func TestInvalidTablesDoNotRunFunctions(t *testing.T) {
	for _, rows := range []string{
		`{"rows":[{"cells":[{"value":"id"},{"value":"id"}]},{"cells":[{},{}]}]}`,
		`{"rows":[{"cells":[{"value":"${key}"}]},{"cells":[{}]}]}`,
		`{"rows":[{"cells":[{"value":"id"}]},{"cells":[{"value":"${count()}"}]},{"cells":[]}]}`,
	} {
		var table godog.Table
		if err := json.Unmarshal([]byte(rows), &table); err != nil {
			t.Fatal(err)
		}
		sc := newScenario(time.Now, nil)
		sc.functions = map[string]func(*Scenario) (any, error){"count": func(*Scenario) (any, error) { t.Error("function ran"); return 0, nil }}
		if _, err := sc.Inline(Arguments{Table: &table}); err == nil || !strings.Contains(err.Error(), "Data Table") {
			t.Errorf("expected table error, got %v", err)
		}
	}
}

func TestFunctionRegistration(t *testing.T) {
	fn := func(*Scenario) (any, error) { return 1, nil }
	for _, name := range []string{"now", "uuid", "wrong()", "1bad", "missing", "taken"} {
		suite := New()
		suite.Use(extension{"functions", func(r *Registry) error {
			r.Function("taken", fn)
			if name == "missing" {
				r.Function(name, nil)
			} else {
				r.Function(name, fn)
			}
			return nil
		}})
		if err := suite.Validate(); err == nil {
			t.Errorf("accepted registration %q", name)
		}
	}
}

func TestRuntimeSecretsAndCycles(t *testing.T) {
	const marker = "SECRET_RUNTIME_SENTINEL"
	t.Setenv("RESOURCE_SECRET", marker)
	t.Setenv("CONFIG_SECRET", marker+"-private-suffix")
	suite := New(WithConfig(tempFile(t, "stepport.yaml", "fixtures: ${env.CONFIG_SECRET}\n")), feature(t, `Scenario: runtime errors
  Given I read a runtime secret`))
	suite.Use(extension{"runtime", func(r *Registry) error {
		r.Function("a", func(s *Scenario) (any, error) { return s.Render("${b()}") })
		r.Function("b", func(s *Scenario) (any, error) { return s.Interpolate("${a()}") })
		r.Function("fail", func(s *Scenario) (any, error) {
			value, err := s.Interpolate("${env.RESOURCE_SECRET}")
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("custom error: %s", value)
		})
		r.Step(Step{ID: "runtime.check", Pattern: "I read a runtime secret", Example: "I read a runtime secret", Usage: "Test runtime errors."}, func(ctx context.Context, _ Arguments) error {
			sc, _ := FromContext(ctx)
			if _, err := sc.Render("${a()}"); err == nil || !strings.Contains(err.Error(), "cyclic") {
				t.Errorf("expected function cycle: %v", err)
			}
			if _, err := sc.Render("${fail()}"); err == nil || !strings.Contains(err.Error(), "custom error: [REDACTED]") {
				t.Error("unprotected callback error")
			}
			sc.Cleanup(func(context.Context) error { return errors.New("cleanup marker " + marker) })
			return errors.New("step marker " + marker + "-private-suffix")
		})
		return nil
	}})
	err := suite.run(t.Context())
	if err == nil || strings.Contains(err.Error(), marker) || strings.Contains(err.Error(), "private-suffix") || !strings.Contains(err.Error(), "step marker [REDACTED]") || !strings.Contains(err.Error(), "cleanup marker [REDACTED]") {
		t.Fatal("missing or unprotected diagnostics")
	}
}

func TestInvalidTemplates(t *testing.T) {
	t.Setenv("MISSING_TEMPLATE_VALUE", "")
	if err := os.Unsetenv("MISSING_TEMPLATE_VALUE"); err != nil {
		t.Fatal(err)
	}
	cyclic := make(map[string]any)
	cyclic["self"] = cyclic
	s := newScenario(time.Now, nil)
	for _, tc := range []struct {
		value  any
		detail string
	}{
		{"${env.MISSING_TEMPLATE_VALUE}", "missing environment variable"},
		{"${env.INVALID.KEY}", "invalid environment reference"},
		{"${invalid name()}", "invalid template function"},
		{"${}", "invalid placeholder"},
		{"${${nested}}", "invalid placeholder"},
		{cyclic, "cyclic template"},
		{json.Number("NaN"), "invalid template number"},
		{make(chan bool), "unsupported template value"},
	} {
		if _, err := s.Render(tc.value); err == nil || !strings.Contains(err.Error(), tc.detail) {
			t.Errorf("wanted %q, got %v", tc.detail, err)
		}
	}
}
