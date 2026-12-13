package fixture

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

var simpleKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// Literal marks a resolved template in an expectation. None of its strings
// may be interpreted as matcher expressions, even in nested containers.
type Literal struct{ Value any }

// Lookup returns data, never another template.
type Lookup func(string) (any, error)

// Render builds a fresh tree. Each occurrence resolves once in stable key order.
func Render(value any, lookup Lookup) (any, error) {
	return render(value, lookup, 0, false)
}

func render(value any, lookup Lookup, depth int, expectation bool) (any, error) {
	if depth > maxDocumentDepth {
		return nil, fmt.Errorf("cyclic template or nesting exceeds %d", maxDocumentDepth)
	}
	switch v := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(v))
		for _, key := range slices.Sorted(maps.Keys(v)) {
			name, err := String(key, lookup)
			if err != nil {
				return nil, fmt.Errorf("object key: %w", err)
			}
			if name == "" && key != "" {
				return nil, errors.New("empty resolved object key")
			}
			if _, exists := result[name]; exists {
				return nil, errors.New("duplicate object key after template resolution")
			}
			result[name], err = render(v[key], lookup, depth+1, expectation)
			if err != nil {
				if simpleKey.MatchString(key) {
					return nil, fmt.Errorf("field %q: %w", key, err)
				}
				return nil, err
			}
		}
		return result, nil
	case []any:
		result := make([]any, len(v))
		for i, item := range v {
			resolved, err := render(item, lookup, depth+1, expectation)
			if err != nil {
				return nil, fmt.Errorf("index %d: %w", i, err)
			}
			result[i] = resolved
		}
		return result, nil
	case string:
		if expectation && strings.Contains(v, "${") {
			result, err := render(v, lookup, depth, false)
			return Literal{result}, err
		}
		if rest, ok := strings.CutPrefix(v, "${"); ok {
			if ref, tail, found := strings.Cut(rest, "}"); found && tail == "" {
				return lookup(ref)
			}
		}
		return String(v, lookup)
	case nil, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return value, nil
	case json.Number, float32, float64:
		if _, err := json.Marshal(v); err != nil || v == json.Number("") {
			return nil, errors.New("invalid template number")
		}
		return value, nil
	default:
		return nil, fmt.Errorf("unsupported template value %T", value)
	}
}

// String interpolates scalar values into text. $$ emits one dollar sign.
func String(text string, lookup Lookup) (string, error) {
	var out strings.Builder
	for {
		prefix, rest, found := strings.Cut(text, "$")
		out.WriteString(prefix)
		if !found {
			return out.String(), nil
		}
		switch {
		case strings.HasPrefix(rest, "$"):
			out.WriteByte('$')
			text = rest[1:]
		case strings.HasPrefix(rest, "{"):
			ref, tail, closed := strings.Cut(rest[1:], "}")
			if !closed {
				return "", errors.New("unclosed placeholder")
			}
			value, err := lookup(ref)
			if err != nil {
				return "", err
			}
			switch v := value.(type) {
			case string:
				out.WriteString(v)
			case nil, []any, map[string]any:
				return "", fmt.Errorf("placeholder %q requires a scalar for interpolation", ref)
			default:
				fmt.Fprint(&out, v)
			}
			text = tail
		default:
			out.WriteByte('$')
			text = rest
		}
	}
}
