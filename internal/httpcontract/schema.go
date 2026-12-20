// Package httpcontract checks a bounded subset of OpenAPI response contracts.
package httpcontract

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/stepport/stepport-go/internal/assertion"
)

type object = map[string]any

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,127}$`)

func only(m object, keys ...string) bool {
	for name := range m {
		if !slices.Contains(keys, name) {
			return false
		}
	}
	return true
}

type compiler struct {
	definitions object
	active      map[string]bool
	remaining   int
}

type schema struct {
	kind       string
	nullable   bool
	choices    []string
	required   []string
	closed     bool
	properties map[string]*schema
	items      *schema
}

func stringList(raw any) ([]string, error) {
	values, ok := raw.([]any)
	if !ok {
		return nil, errors.New("expected an array of strings")
	}
	out := make([]string, len(values))
	seen := map[string]bool{}
	for i, v := range values {
		s, ok := v.(string)
		if !ok || seen[s] {
			return nil, errors.New("expected distinct strings")
		}
		seen[s] = true
		out[i] = s
	}
	return out, nil
}

// Compile every branch of the chosen schema, even optional properties absent
// from this response. An unsupported constraint must never silently pass.
func (c *compiler) compile(raw any, depth int) (*schema, error) {
	c.remaining--
	if depth > 64 || c.remaining < 0 {
		return nil, errors.New("schema limit exceeded")
	}
	m, ok := raw.(object)
	if !ok || !only(m, "$ref", "type", "enum", "properties", "required", "additionalProperties", "items", "description") {
		return nil, errors.New("invalid schema or unsupported keyword")
	}
	if v, exists := m["$ref"]; exists {
		ref, _ := v.(string)
		name, local := strings.CutPrefix(ref, "#/components/schemas/")
		if len(m) != 1 || !local || !identifier.MatchString(name) {
			return nil, errors.New("expected a local schema reference without siblings")
		}
		if c.active[name] {
			return nil, errors.New("cyclic schema reference")
		}
		definition, found := c.definitions[name]
		if !found {
			return nil, errors.New("missing schema reference")
		}
		c.active[name] = true
		result, err := c.compile(definition, depth+1)
		delete(c.active, name)
		return result, err
	}
	s := new(schema)
	s.kind, _ = m["type"].(string)
	if types, ok := m["type"].([]any); ok {
		names, err := stringList(types)
		if err != nil || len(names) != 2 || !slices.Contains(names, "null") {
			return nil, errors.New("expected a nullable type pair")
		}
		s.kind, s.nullable = names[0], true
		if s.kind == "null" {
			s.kind = names[1]
		}
	}
	for key, kind := range map[string]string{"items": "array", "enum": "string", "properties": "object", "required": "object", "additionalProperties": "object"} {
		if _, exists := m[key]; exists && s.kind != kind {
			return nil, errors.New("unsupported constraint for schema type")
		}
	}
	switch s.kind {
	case "object":
		if err := c.compileObject(s, m, depth); err != nil {
			return nil, err
		}
	case "array":
		item, err := c.compile(m["items"], depth+1)
		if err != nil {
			return nil, err
		}
		s.items = item
	case "string":
		if raw, ok := m["enum"]; ok {
			choices, err := stringList(raw)
			if err != nil || len(choices) == 0 || s.nullable {
				return nil, errors.New("expected a nonempty enum on a non-nullable string")
			}
			s.choices = choices
		}
	case "number", "integer", "boolean", "null":
	default:
		return nil, errors.New("missing or unsupported schema type")
	}
	return s, nil
}

func (c *compiler) compileObject(s *schema, m object, depth int) error {
	if value, ok := m["additionalProperties"]; ok {
		allow, valid := value.(bool)
		if !valid {
			return errors.New("expected boolean additionalProperties")
		}
		s.closed = !allow
	}
	if raw, ok := m["properties"]; ok {
		props, ok := raw.(object)
		if !ok {
			return errors.New("invalid schema properties")
		}
		s.properties = make(map[string]*schema, len(props))
		for _, name := range slices.Sorted(maps.Keys(props)) {
			if !identifier.MatchString(name) {
				return errors.New("unsupported property name")
			}
			child, err := c.compile(props[name], depth+1)
			if err != nil {
				return fmt.Errorf(".%s: %w", name, err)
			}
			s.properties[name] = child
		}
	}
	if req, ok := m["required"]; ok {
		names, err := stringList(req)
		if err != nil {
			return err
		}
		for _, name := range names {
			if s.properties[name] == nil {
				return errors.New("required property has no schema")
			}
		}
		s.required = names
	}
	return nil
}

func (s *schema) check(value any, path string) error {
	if value == nil && (s.kind == "null" || s.nullable) {
		return nil
	}
	switch v := value.(type) {
	case object:
		if s.kind != "object" {
			break
		}
		for _, key := range s.required {
			if _, found := v[key]; !found {
				return fmt.Errorf("%s.%s: missing required field", path, key)
			}
		}
		for _, key := range slices.Sorted(maps.Keys(v)) {
			child := s.properties[key]
			if child == nil {
				// Unknown names and all values can come from untrusted input.
				if s.closed {
					return fmt.Errorf("%s: unexpected field", path)
				}
				continue
			}
			if err := child.check(v[key], path+"."+key); err != nil {
				return err
			}
		}
		return nil
	case []any:
		if s.kind != "array" {
			break
		}
		for i, item := range v {
			if err := s.items.check(item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
		return nil
	case string:
		if s.kind == "string" {
			if s.choices != nil && !slices.Contains(s.choices, v) {
				return fmt.Errorf("%s: outside enum", path)
			}
			return nil
		}
	case bool:
		if s.kind == "boolean" {
			return nil
		}
	case json.Number:
		if s.kind == "number" || s.kind == "integer" && assertion.IsInteger(v) {
			return nil
		}
	}
	return fmt.Errorf("%s: expected %s", path, s.kind)
}
