// Package pattern compiles the portable StepPort pattern subset.
package pattern

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Compile anchors literal text and captures only the two supported slots.
func Compile(text string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	for len(text) > 0 {
		i := strings.IndexAny(text, "{}")
		if i < 0 {
			b.WriteString(regexp.QuoteMeta(text))
			break
		}
		b.WriteString(regexp.QuoteMeta(text[:i]))
		text = text[i:]
		switch {
		case strings.HasPrefix(text, "{string}"):
			b.WriteString(`("(?:[^"\\\r\n]|\\["\\])+")`)
			text = text[len("{string}"):]
		case strings.HasPrefix(text, "{int}"):
			b.WriteString(`([0-9]+)`)
			text = text[len("{int}"):]
		default:
			return nil, fmt.Errorf("expected {string} or {int} at %q", text)
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// Values keeps numbers as digit strings to avoid losing precision.
func Values(re *regexp.Regexp, text string) ([]string, error) {
	match := re.FindStringSubmatch(text)
	if match == nil {
		return nil, fmt.Errorf("step does not match %s", re)
	}
	values := match[1:]
	for i, raw := range values {
		if raw[0] == '"' {
			value, err := strconv.Unquote(raw)
			if err != nil {
				return nil, err
			}
			values[i] = value
		}
	}
	return values, nil
}
