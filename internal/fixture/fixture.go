// Package fixture resolves the JSON inputs shared by the HTTP extensions.
package fixture

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stepport/stepport-go"
)

// Load confines files to the fixture tree, including through symlinks.
func Load(sc *stepport.Scenario, root, name string) (any, error) {
	if root == "" {
		return nil, errors.New("configure a fixtures directory before using files")
	}
	if !filepath.IsLocal(name) {
		return nil, fmt.Errorf("fixture %q must be relative to the fixture directory", name)
	}
	file, err := os.OpenInRoot(root, name)
	if err != nil {
		return nil, fmt.Errorf("open fixture %q: %w", name, err)
	}
	defer file.Close()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read fixture %q: %w", name, err)
	}
	if len(data) > limit {
		return nil, fmt.Errorf("fixture %q exceeds %d bytes", name, limit)
	}
	value, err := Decode(data)
	if err == nil {
		value, err = Resolve(sc, value)
	}
	if err != nil {
		return nil, fmt.Errorf("fixture %q: %w", name, err)
	}
	return value, nil
}

// Decode accepts exactly one JSON value and retains the original number tokens.
func Decode(data []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return nil, fmt.Errorf("invalid JSON at byte %d", syntax.Offset)
		}
		return nil, errors.New("incomplete JSON")
	}
	if len(bytes.Trim(data[d.InputOffset():], " \t\r\n")) != 0 {
		return nil, errors.New("unexpected content after JSON value")
	}
	return v, nil
}

// Resolve expands values once. Never treat scenario data as template source.
func Resolve(sc *stepport.Scenario, value any) (any, error) {
	switch v := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(v))
		for _, key := range slices.Sorted(maps.Keys(v)) {
			name, err := String(sc, key)
			if err != nil {
				return nil, err
			}
			if _, exists := result[name]; exists {
				return nil, errors.New("duplicate object key after template resolution")
			}
			result[name], err = Resolve(sc, v[key])
			if err != nil {
				return nil, fmt.Errorf("field %q: %w", key, err)
			}
		}
		return result, nil
	case []any:
		result := make([]any, len(v))
		for i, item := range v {
			resolved, err := Resolve(sc, item)
			if err != nil {
				return nil, fmt.Errorf("index %d: %w", i, err)
			}
			result[i] = resolved
		}
		return result, nil
	case string:
		if ref, ok := strings.CutPrefix(v, "${"); ok && strings.HasSuffix(ref, "}") && strings.Count(ref, "}") == 1 {
			return lookup(sc, strings.TrimSuffix(ref, "}"))
		}
		return String(sc, v)
	default:
		return value, nil
	}
}

// String expands a text field, such as a path or header, without JSON quoting.
func String(sc *stepport.Scenario, text string) (string, error) {
	var out strings.Builder
	for {
		prefix, rest, ok := strings.Cut(text, "${")
		out.WriteString(prefix)
		if !ok {
			return out.String(), nil
		}
		ref, suffix, closed := strings.Cut(rest, "}")
		if !closed {
			return "", errors.New("unclosed placeholder")
		}
		value, err := lookup(sc, ref)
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
		text = suffix
	}
}

func lookup(sc *stepport.Scenario, ref string) (any, error) {
	if ref == "uuid()" {
		return sc.UUID()
	}
	return sc.Resolve(ref)
}
