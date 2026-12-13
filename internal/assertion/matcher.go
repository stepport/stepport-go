package assertion

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var uuid = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// time.Parse alone accepts a comma, a single-digit hour, out-of-range
// zone offsets and truncated fractions beyond nanosecond precision.
var timestamp = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{1,9})?(Z|[+-]([01]\d|2[0-3]):[0-5]\d)$`)

func instant(text string) (time.Time, bool) {
	if !timestamp.MatchString(text) {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, text)
	return t, err == nil
}

func Reserved(name string) bool {
	switch name {
	case "uuid", "datetime", "number", "string", "boolean", "object", "array", "null",
		"notNull", "ignore", "absent", "regex":
		return true
	}
	return false
}

func (c *comparison) matcher(path, expr string) (check, error) {
	body, closed := strings.CutSuffix(expr[2:], "}")
	if !closed {
		return nil, fmt.Errorf("%s: unclosed matcher", path)
	}
	name, argument, hasArg := strings.Cut(body, ":")
	if hasArg && name != "regex" {
		return nil, fmt.Errorf("%s: unexpected matcher argument", path)
	}
	var predicate func(any) bool
	var description string
	switch name {
	case "ignore":
		return func(any) error { return nil }, nil
	case "absent":
		return nil, fmt.Errorf("%s: absent requires an object field", path)
	case "notNull":
		description, predicate = "a non-null value", func(v any) bool { return v != nil }
	case "null":
		description, predicate = "null", func(v any) bool { return v == nil }
	case "string":
		description, predicate = "a string", func(v any) bool { _, ok := v.(string); return ok }
	case "number":
		description, predicate = "a number", func(v any) bool { _, ok := number(v); return ok }
	case "boolean":
		description, predicate = "a boolean", func(v any) bool { _, ok := v.(bool); return ok }
	case "object":
		description, predicate = "an object", func(v any) bool { _, ok := v.(map[string]any); return ok }
	case "array":
		description, predicate = "an array", func(v any) bool { _, ok := v.([]any); return ok }
	case "uuid":
		description, predicate = "a UUID", func(v any) bool { s, _ := v.(string); return uuid.MatchString(s) }
	case "datetime":
		description, predicate = "an RFC 3339 datetime", func(v any) bool {
			s, _ := v.(string)
			_, ok := instant(s)
			return ok
		}
	case "regex":
		re, err := regexp.Compile(argument)
		if argument == "" || err != nil {
			return nil, fmt.Errorf("%s: invalid regular expression", path)
		}
		description, predicate = "a string matching the regular expression", func(v any) bool {
			s, ok := v.(string)
			return ok && re.MatchString(s)
		}
	default:
		predicate = c.Matchers[name]
		if predicate == nil {
			return nil, fmt.Errorf("%s: unknown matcher", path)
		}
		description = "a match for " + name
	}
	return func(actual any) (err error) {
		defer func() {
			if recover() != nil {
				// Custom predicates can panic with the entire received value.
				err = fmt.Errorf("%s: matcher panicked", path)
			}
		}()
		if !predicate(actual) {
			return difference(path + ": expected " + description)
		}
		return nil
	}, nil
}
