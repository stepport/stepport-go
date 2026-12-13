package fixture

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const maxDocumentDepth = 128

func decodeJSON(data []byte) (any, error) {
	if err := checkUTF8(data); err != nil {
		return nil, err
	}
	if err := checkSurrogates(data); err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	v, err := jsonValue(d, data, 0)
	if err != nil {
		// Token reports some offsets relative to the current value. On a
		// syntax error, get the absolute offset without quoting input.
		var syntax *json.SyntaxError
		if errors.As(json.Unmarshal(data, new(json.RawMessage)), &syntax) {
			return nil, fmt.Errorf("invalid JSON at byte %d", max(1, syntax.Offset))
		}
		return nil, err
	}
	tail := bytes.TrimLeft(data[d.InputOffset():], " \t\r\n")
	if len(tail) != 0 {
		return nil, fmt.Errorf("unexpected content after JSON value at byte %d", len(data)-len(tail)+1)
	}
	return v, nil
}

func checkUTF8(data []byte) error {
	if !utf8.Valid(data) {
		for i := 0; i < len(data); {
			r, width := utf8.DecodeRune(data[i:])
			if r == utf8.RuneError && width == 1 {
				return fmt.Errorf("invalid UTF-8 at byte %d", i+1)
			}
			i += width
		}
	}
	return nil
}

// encoding/json silently replaces unpaired surrogate escapes with U+FFFD.
// Leave syntax checks for malformed escapes to the decoder.
func checkSurrogates(data []byte) error {
	for i := 0; i+6 <= len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		if data[i+1] != 'u' {
			i++ // Skip escaped backslashes as well.
			continue
		}
		first, _ := strconv.ParseUint(string(data[i+2:i+6]), 16, 16)
		if !utf16.IsSurrogate(rune(first)) {
			i += 5
			continue
		}
		if i+12 <= len(data) && data[i+6] == '\\' && data[i+7] == 'u' {
			second, _ := strconv.ParseUint(string(data[i+8:i+12]), 16, 16)
			if utf16.DecodeRune(rune(first), rune(second)) != utf8.RuneError {
				i += 11
				continue
			}
		}
		return fmt.Errorf("unpaired JSON surrogate at byte %d", i+1)
	}
	return nil
}

// Decode tokens directly so duplicate keys are visible before insertion.
func jsonValue(d *json.Decoder, data []byte, depth int) (any, error) {
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	if depth >= maxDocumentDepth {
		return nil, fmt.Errorf("JSON nesting exceeds %d at byte %d", maxDocumentDepth, d.InputOffset())
	}
	var result any
	switch delim {
	case '{':
		object := make(map[string]any)
		for d.More() {
			start := d.InputOffset()
			key, err := d.Token()
			if err != nil {
				return nil, err
			}
			name := key.(string) // Token requires string keys in object position.
			if _, exists := object[name]; exists {
				pos := int(start) + bytes.IndexByte(data[start:], '"') + 1
				return nil, fmt.Errorf("duplicate JSON key at byte %d", pos)
			}
			value, err := jsonValue(d, data, depth+1)
			if err != nil {
				return nil, err
			}
			object[name] = value
		}
		result = object
	case '[':
		array := []any{}
		for d.More() {
			value, err := jsonValue(d, data, depth+1)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		result = array
	}
	// The decoder enforces matching closing delimiters.
	_, err = d.Token()
	return result, err
}

var yamlLine = regexp.MustCompile(`^yaml: line [0-9]+`)

// YAMLValue lets an extension load an embedded resource using the same
// number and scalar rules as a standalone YAML file.
type YAMLValue struct{ Value any }

func (v *YAMLValue) UnmarshalYAML(node *yaml.Node) error {
	value, err := yamlValue(node, 0)
	v.Value = value
	return err
}

func decodeYAML(data []byte) (any, error) {
	if err := checkUTF8(data); err != nil {
		return nil, err
	}
	d := yaml.NewDecoder(bytes.NewReader(data))
	var doc, extra yaml.Node
	if err := d.Decode(&doc); err != nil {
		return nil, yamlError(err)
	}
	if err := d.Decode(&extra); err != io.EOF {
		if err != nil {
			return nil, yamlError(err)
		}
		return nil, yamlAt(&extra, "expected a single YAML document")
	}
	return yamlValue(doc.Content[0], 0)
}

func yamlError(err error) error {
	// The parser can quote invalid tags and anchors. Keep only its line.
	where := strings.TrimPrefix(yamlLine.FindString(err.Error()), "yaml: ")
	if where == "" {
		where = "line 1"
	}
	return fmt.Errorf("invalid YAML at %s", where)
}

func yamlAt(n *yaml.Node, reason string) error {
	return fmt.Errorf("%s at line %d, column %d", reason, n.Line, n.Column)
}

func yamlValue(n *yaml.Node, depth int) (any, error) {
	if n.Anchor != "" || n.Kind == yaml.AliasNode || n.Style&yaml.TaggedStyle != 0 {
		return nil, yamlAt(n, "unsupported YAML anchor, alias or explicit tag")
	}
	if n.Kind == yaml.ScalarNode {
		return yamlScalar(n)
	}
	if depth >= maxDocumentDepth {
		return nil, yamlAt(n, fmt.Sprintf("YAML nesting exceeds %d", maxDocumentDepth))
	}
	switch n.Kind {
	case yaml.MappingNode:
		object := make(map[string]any, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Kind != yaml.ScalarNode {
				return nil, yamlAt(key, "expected a YAML string key")
			}
			field, err := yamlValue(key, depth+1)
			if err != nil {
				return nil, err
			}
			name, ok := field.(string)
			if !ok {
				return nil, yamlAt(key, "expected a YAML string key")
			}
			if _, exists := object[name]; exists {
				return nil, yamlAt(key, "duplicate YAML key")
			}
			value, err := yamlValue(n.Content[i+1], depth+1)
			if err != nil {
				return nil, err
			}
			object[name] = value
		}
		return object, nil
	case yaml.SequenceNode:
		array := make([]any, len(n.Content))
		for i, child := range n.Content {
			value, err := yamlValue(child, depth+1)
			if err != nil {
				return nil, err
			}
			array[i] = value
		}
		return array, nil
	}
	return nil, yamlAt(n, "unsupported YAML node")
}

var jsonNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

func yamlScalar(n *yaml.Node) (any, error) {
	// Even a valid decimal may be tagged as text if its exponent overflows
	// float64. Always use the original plain scalar for numeric recognition.
	if n.Style == 0 && jsonNumber.MatchString(n.Value) {
		return json.Number(n.Value), nil
	}
	switch n.ShortTag() {
	case "!!str", "!!timestamp":
		return n.Value, nil
	case "!!null":
		return nil, nil
	case "!!bool":
		return strings.EqualFold(n.Value, "true"), nil
	case "!!int", "!!float":
		return nil, yamlAt(n, "expected a JSON number in YAML")
	}
	return nil, yamlAt(n, "unsupported YAML scalar")
}
