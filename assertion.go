package stepport

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/stepport/stepport-go/internal/assertion"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/selector"
)

// MatchOptions applies to the entire comparison. The zero value requires
// exact objects and ordered arrays, and recognises matcher expressions.
type MatchOptions struct {
	AllowExtraFields bool          `yaml:"allowExtraFields"`
	UnorderedArrays  bool          `yaml:"unorderedArrays"`
	NumberTolerance  json.Number   `yaml:"numberTolerance"` // Absolute, inclusive. Empty means exact.
	TimeTolerance    time.Duration `yaml:"timeTolerance"`   // Positive values compare RFC 3339 instants.
	Literal          bool          `yaml:"literal"`         // Disable matcher syntax in expected strings.
}

type assertionConfig struct {
	Wait     waitConfig
	Fixtures map[string]MatchOptions
}

func (a assertionConfig) validate() error {
	if a.Wait.Timeout <= 0 {
		return fmt.Errorf("assertions.wait.timeout must be positive")
	}
	if a.Wait.Interval <= 0 {
		return fmt.Errorf("assertions.wait.interval must be positive")
	}
	for _, name := range slices.Sorted(maps.Keys(a.Fixtures)) {
		if !fs.ValidPath(name) || strings.ContainsAny(name, `\:`) || !slices.Contains([]string{".json", ".yaml", ".yml"}, strings.ToLower(path.Ext(name))) {
			return fmt.Errorf("assertions.fixtures: expected a clean relative JSON or YAML path, got %q", name)
		}
		if err := a.Fixtures[name].comparison(nil).Validate(); err != nil {
			return fmt.Errorf("assertions.fixtures.%s: %w", name, err)
		}
	}
	return nil
}

// Matcher registers a suite-wide predicate such as #{invoiceID}. It receives
// a copy of the value. Keep it deterministic and free of side effects.
func (r *Registry) Matcher(name string, predicate func(any) bool) {
	if r.err != nil {
		return
	}
	if !identifier.MatchString(name) || predicate == nil {
		r.err = fmt.Errorf("invalid matcher %q", name)
		return
	}
	if assertion.Reserved(name) || r.plan.matchers[name] != nil {
		r.err = fmt.Errorf("duplicate matcher %q", name)
		return
	}
	r.plan.matchers[name] = func(value any) bool {
		copied, _ := copyValue(value, 0) // Match validates the actual tree first.
		return predicate(copied)
	}
}

// Match compares scenario values and reports the first difference in stable
// path order. Use Literal when the entire expectation comes from another service.
func (s *Scenario) Match(expected, actual any, options MatchOptions) error {
	want, err := copyValue(expected, 0)
	if err != nil {
		return s.protect(fmt.Errorf("invalid expectation: %w", err))
	}
	return s.compare(want, actual, options)
}

// MatchFixture accepts a decoded value for JSON or YAML and a string for
// XML or text. XML uses structural comparison and text uses exact equality.
// Only matcher expressions written in the file are active. All placeholder
// results are literal data, including objects and arrays. The fixture path
// selects its options from assertions.fixtures in the suite configuration.
func (s *Scenario) MatchFixture(name string, actual any) error {
	switch strings.ToLower(path.Ext(name)) {
	case ".xml", ".txt", ".text":
		text, ok := actual.(string)
		if !ok || !utf8.ValidString(text) {
			return fmt.Errorf("invalid UTF-8 or non-string input for a text or XML fixture")
		}
		resource, err := s.Load(name)
		if err != nil {
			return err
		}
		want := resource.Value.(string)
		if resource.Format == "xml" {
			return s.protect(assertion.MatchXML(want, text))
		}
		if text != want {
			return fmt.Errorf("text mismatch")
		}
		return nil
	}
	want, err := fixture.Expectation(s.fixtures, name, s.lookup)
	if err != nil {
		return s.protect(err)
	}
	return s.compare(want, actual, s.assertions.Fixtures[path.Clean(name)])
}

// PrepareFixture resolves a text, JSON or YAML fixture once for sequential
// observations in this scenario. Only an ordinary difference returns false
// without an error. Invalid input and matcher failures stop the observation.
func (s *Scenario) PrepareFixture(name string) (func(any) (bool, error), error) {
	switch strings.ToLower(path.Ext(name)) {
	case ".txt", ".text":
		resource, err := s.Load(name)
		if err != nil {
			return nil, err
		}
		return func(actual any) (bool, error) {
			text, ok := actual.(string)
			if !ok || !utf8.ValidString(text) {
				return false, fmt.Errorf("expected UTF-8 text")
			}
			return text == resource.Value, nil
		}, nil
	case ".json", ".yaml", ".yml":
	default:
		return nil, fmt.Errorf("expected a text, JSON or YAML fixture")
	}
	want, err := fixture.Expectation(s.fixtures, name, s.lookup)
	if err != nil {
		return nil, s.protect(err)
	}
	options := s.assertions.Fixtures[path.Clean(name)]
	test, err := options.comparison(s.matchers).Predicate(want)
	if err != nil {
		return nil, s.protect(err)
	}
	return func(actual any) (bool, error) {
		value, err := copyValue(actual, 0)
		if err != nil {
			return false, s.protect(err)
		}
		matched, err := test(value)
		return matched, s.protect(err)
	}, nil
}

// MatchFixtureCandidates returns the zero-based indices matching a JSON or
// YAML fixture, in input order. Resolve placeholders once for the whole set.
// An invalid fixture, candidate or comparison aborts the entire selection.
func (s *Scenario) MatchFixtureCandidates(name string, candidates []any) ([]int, error) {
	want, err := fixture.Expectation(s.fixtures, name, s.lookup)
	if err != nil {
		return nil, s.protect(err)
	}
	values := make([]any, len(candidates))
	for i, candidate := range candidates {
		values[i], err = copyValue(candidate, 0)
		if err != nil {
			return nil, s.protect(fmt.Errorf("invalid candidate %d: %w", i, err))
		}
	}
	options := s.assertions.Fixtures[path.Clean(name)]
	matches, err := options.comparison(s.matchers).Matching(want, values)
	return matches, s.protect(err)
}

func (s *Scenario) compare(expected, actual any, options MatchOptions) error {
	got, err := copyValue(actual, 0)
	if err != nil {
		return s.protect(fmt.Errorf("invalid actual value: %w", err))
	}
	return s.protect(options.comparison(s.matchers).Match(expected, got))
}

func (options MatchOptions) comparison(matchers map[string]func(any) bool) assertion.Comparison {
	return assertion.Comparison{
		AllowExtraFields: options.AllowExtraFields,
		UnorderedArrays:  options.UnorderedArrays,
		NumberTolerance:  options.NumberTolerance,
		TimeTolerance:    options.TimeTolerance,
		Literal:          options.Literal,
		Matchers:         matchers,
	}
}

// JSONPath selects zero or more nodes using RFC 9535 child segments.
// A null contributes one nil. Selected objects and arrays refer to the input.
func JSONPath(value any, path string) ([]any, error) {
	return selector.JSONPath(value, path)
}

// XPath returns string values selected by absolute child paths in document
// order. Bind prefixes to namespace URIs explicitly. Use nil for no bindings.
func XPath(document, path string, namespaces map[string]string) ([]any, error) {
	return selector.XPath(document, path, namespaces)
}
