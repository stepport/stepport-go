package main

import (
	"strings"

	"github.com/stepport/stepport-go/internal/assertion"
	"github.com/stepport/stepport-go/internal/fixture"
)

// Compile static expectations with the runtime matcher compiler.
// Registration can supply custom names. Never run a predicate or resolve
// template data, which fixture.Expectation treats as literal.
func fixtureMatchers(value any, field bool) bool {
	switch v := value.(type) {
	case map[string]any:
		for _, item := range v {
			if !fixtureMatchers(item, true) {
				return false
			}
		}
	case []any:
		for _, item := range v {
			if !fixtureMatchers(item, false) {
				return false
			}
		}
	case string:
		if !strings.HasPrefix(v, "#{") || strings.Contains(v, "${") {
			return true
		}
		if name, closed := strings.CutSuffix(v[2:], "}"); closed && storageIdentifier.MatchString(name) && !assertion.Reserved(name) {
			return true
		}
		// Preserve dollar escaping and the object context of #{absent}.
		text, err := fixture.String(v, storageReference)
		if err != nil {
			return false
		}
		var expected any = text
		if field {
			expected = map[string]any{"field": text}
		}
		_, err = (assertion.Comparison{}).Predicate(expected)
		return err == nil
	}
	return true
}
