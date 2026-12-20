// Package assertion compares decoded values independently of their source.
package assertion

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/redact"
)

type Comparison struct {
	AllowExtraFields bool
	UnorderedArrays  bool
	NumberTolerance  json.Number
	TimeTolerance    time.Duration
	Literal          bool
	Matchers         map[string]func(any) bool
}

// Only a difference can be retried against another item of an unordered
// array. Invalid expectations and matcher failures abort the comparison.
type difference string

func (d difference) Error() string { return string(d) }

type check func(actual any) error

type comparison struct {
	Comparison
	pairsLeft int
}

func (c Comparison) Validate() error {
	if c.TimeTolerance < 0 {
		return errors.New("time tolerance must be nonnegative")
	}
	if c.NumberTolerance != "" {
		if _, err := closeNumber("0", "0", c.NumberTolerance); err != nil {
			return err
		}
	}
	return nil
}

func (c Comparison) Match(expected, actual any) error {
	test, err := c.prepare(expected)
	if err != nil {
		return err
	}
	if err := test(actual); err != nil {
		return diagnostic.Mark(diagnostic.Mismatch, err)
	}
	return nil
}

const pairBudget = 65536

func (c Comparison) prepare(expected any) (check, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	run := comparison{Comparison: c, pairsLeft: pairBudget}
	return run.compile("$", expected, c.Literal)
}

// Predicate compiles once for sequential observations. Each independent
// snapshot gets the same work limit as a standalone comparison.
func (c Comparison) Predicate(expected any) (func(any) (bool, error), error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	run := comparison{Comparison: c}
	test, err := run.compile("$", expected, c.Literal)
	if err != nil {
		return nil, err
	}
	return func(actual any) (bool, error) {
		run.pairsLeft = pairBudget
		err := test(actual)
		if _, mismatch := err.(difference); mismatch {
			return false, nil
		}
		return err == nil, err
	}, nil
}

// Matching reuses the compiled expectation and the unordered pair budget
// across candidates. Only an ordinary difference rules out one candidate.
func (c Comparison) Matching(expected any, candidates []any) ([]int, error) {
	test, err := c.prepare(expected)
	if err != nil {
		return nil, err
	}
	var matches []int
	for i, candidate := range candidates {
		if err := test(candidate); err == nil {
			matches = append(matches, i)
		} else if _, ok := err.(difference); !ok {
			return nil, err
		}
	}
	return matches, nil
}

func (c *comparison) compile(path string, expected any, literal bool) (check, error) {
	if v, ok := expected.(fixture.Literal); ok {
		expected, literal = v.Value, true
	}
	switch v := expected.(type) {
	case map[string]any:
		return c.object(path, v, literal)
	case []any:
		return c.array(path, v, literal)
	case string:
		if !literal && strings.HasPrefix(v, "#{") {
			return c.matcher(path, v)
		}
		if !literal && strings.HasPrefix(v, "##") && strings.HasPrefix(strings.TrimLeft(v, "#"), "{") {
			expected = v[1:]
		}
		if c.TimeTolerance > 0 {
			if when, ok := instant(v); ok {
				return func(actual any) error {
					s, _ := actual.(string)
					got, ok := instant(s)
					if !ok || got.Before(when.Add(-c.TimeTolerance)) || got.After(when.Add(c.TimeTolerance)) {
						return difference(path + ": outside time tolerance")
					}
					return nil
				}, nil
			}
		}
	}
	if n, ok := number(expected); ok {
		return c.numeric(path, n), nil
	}
	return func(actual any) error {
		if actual != expected {
			return difference(path + ": value mismatch")
		}
		return nil
	}, nil
}

func (c *comparison) numeric(path string, want json.Number) check {
	return func(actual any) error {
		got, ok := number(actual)
		if !ok {
			return difference(path + ": expected a number")
		}
		equal, err := closeNumber(want, got, c.NumberTolerance)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if equal {
			return nil
		}
		if len(want) > 80 || len(got) > 80 {
			return difference(path + ": numeric value mismatch")
		}
		return difference(fmt.Sprintf("%s: expected %s, got %s", path, want, got))
	}
}

var simpleKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// A large key above a wide array must not be copied into every compiled
// child's path. Keep long paths at the last complete segment.
func childPath(path, segment string) string {
	if strings.HasSuffix(path, "...") {
		return path
	}
	if len(path)+len(segment) > 256 {
		return path + "..."
	}
	return path + segment
}

func fieldPath(path, key string) string {
	if len(key) > 80 {
		return childPath(path, "[*]")
	}
	if simpleKey.MatchString(key) {
		return childPath(path, "."+key)
	}
	quoted, _ := json.Marshal(key)
	return childPath(path, "["+string(quoted)+"]")
}

func (c *comparison) object(path string, want map[string]any, literal bool) (check, error) {
	keys := slices.Sorted(maps.Keys(want))
	tests := make(map[string]check, len(keys))
	for _, k := range keys {
		if !literal && want[k] == "#{absent}" {
			continue
		}
		test, err := c.compile(fieldPath(path, k), want[k], literal)
		if err != nil {
			if redact.SensitiveKey(k) {
				return nil, fmt.Errorf("%s: invalid expectation", fieldPath(path, k))
			}
			return nil, err
		}
		tests[k] = test
	}
	return func(actual any) error {
		got, ok := actual.(map[string]any)
		if !ok {
			return difference(path + ": expected an object")
		}
		for _, k := range keys {
			item, exists := got[k]
			test := tests[k]
			if test == nil {
				if exists {
					return difference(fieldPath(path, k) + ": expected field to be absent")
				}
				continue
			}
			if !exists {
				return difference(fieldPath(path, k) + ": missing field")
			}
			if err := test(item); err != nil {
				if redact.SensitiveKey(k) {
					if _, ok := err.(difference); !ok {
						return fmt.Errorf("%s: comparison failed", fieldPath(path, k))
					}
					return difference(fieldPath(path, k) + ": value mismatch")
				}
				return err
			}
		}
		if !c.AllowExtraFields && len(got) > len(tests) {
			for _, k := range slices.Sorted(maps.Keys(got)) {
				if tests[k] == nil {
					if len(k) <= 80 && simpleKey.MatchString(k) {
						return difference(fieldPath(path, k) + ": unexpected field")
					}
					return difference(path + ": unexpected field")
				}
			}
		}
		return nil
	}, nil
}

func (c *comparison) array(path string, want []any, literal bool) (check, error) {
	tests := make([]check, len(want))
	for i, item := range want {
		test, err := c.compile(childPath(path, fmt.Sprintf("[%d]", i)), item, literal)
		if err != nil {
			return nil, err
		}
		tests[i] = test
	}
	return func(actual any) error {
		got, ok := actual.([]any)
		if !ok {
			return difference(path + ": expected an array")
		}
		if len(got) != len(tests) {
			return difference(fmt.Sprintf("%s: expected %d items, got %d", path, len(tests), len(got)))
		}
		if c.UnorderedArrays {
			return c.unordered(path, tests, got)
		}
		for i, test := range tests {
			if err := test(got[i]); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

// Find a one-to-one assignment by augmenting paths. For [ignore, 1] versus
// [1, 2], a greedy algorithm would consume the only match for 1 too early.
func (c *comparison) unordered(path string, tests []check, got []any) error {
	n := len(tests)
	if n == 0 {
		return nil
	}
	if n > c.pairsLeft/n {
		return fmt.Errorf("%s: unordered array comparison exceeds 65536 candidate pairs", path)
	}
	c.pairsLeft -= n * n
	candidates := make([][]int, n)
	owner := make([]int, n)
	for i, test := range tests {
		owner[i] = -1
		for j, item := range got {
			err := test(item)
			if err == nil {
				candidates[i] = append(candidates[i], j)
			} else if _, ok := err.(difference); !ok {
				return err
			}
		}
	}
	var assign func(int, []bool) bool
	assign = func(i int, seen []bool) bool {
		for _, j := range candidates[i] {
			if seen[j] {
				continue
			}
			seen[j] = true
			if owner[j] < 0 || assign(owner[j], seen) {
				owner[j] = i
				return true
			}
		}
		return false
	}
	for i := range tests {
		if !assign(i, make([]bool, n)) {
			return difference(fmt.Sprintf("%s[%d]: no distinct matching item", path, i))
		}
	}
	return nil
}
