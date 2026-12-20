// Package fixture parses resources before expanding their values.
package fixture

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/stepport/stepport-go/internal/diagnostic"
)

const maxSize = 1 << 20

// Load confines reads to regular files under root, even through symlinks.
func Load(root, name string, lookup Lookup) (string, any, error) {
	label, data, err := read(root, name)
	if err != nil {
		return "", nil, err
	}
	format, v, err := Parse(label, data, lookup)
	if err != nil {
		return "", nil, fmt.Errorf("fixture %q: %w", name, err)
	}
	return format, v, nil
}

// Open confines a streaming read to a regular file in the fixture tree.
// The caller owns the file and must bound reads and close it.
func Open(root, name string) (*os.File, error) {
	if root == "" {
		return nil, errors.New("configure a fixtures directory before using files")
	}
	if !filepath.IsLocal(name) || strings.Contains(name, `\`) || strings.Contains(name, ":") {
		return nil, fmt.Errorf("fixture %q must be relative to the fixture directory", name)
	}
	for dir := range strings.SplitSeq(name, "/") {
		if dir == ".." {
			return nil, fmt.Errorf("fixture %q contains a parent path", name)
		}
	}
	tree, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("open fixture %q: %w", name, err)
	}
	defer func() { _ = tree.Close() }()
	info, err := tree.Stat(name)
	if err != nil {
		return nil, fmt.Errorf("open fixture %q: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("fixture %q must be a regular file", name)
	}
	file, err := tree.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open fixture %q: %w", name, err)
	}
	return file, nil
}

func read(root, name string) (string, []byte, error) {
	file, err := Open(root, name)
	if err != nil {
		return "", nil, diagnostic.Mark(diagnostic.Reference, err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		return "", nil, fmt.Errorf("read fixture %q: %w", name, err)
	}
	ext := strings.TrimPrefix(filepath.Ext(name), ".")
	if ext == "" {
		return "", nil, fmt.Errorf("fixture %q has no format extension", name)
	}
	return strings.ToLower(ext), data, nil
}

// Structured reads a JSON or YAML fixture before placeholder expansion.
func Structured(root, name string) (any, error) {
	label, data, err := read(root, name)
	if err != nil {
		return nil, err
	}
	value, err := Document(label, data)
	if err != nil {
		return nil, fmt.Errorf("fixture %q: %w", name, err)
	}
	return value, nil
}

// Format normalises a file extension or Doc String label without reading
// the body. An empty result denotes an unsupported format.
func Format(label string) string {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "json", "application/json":
		return "json"
	case "yaml", "yml", "application/yaml", "text/yaml":
		return "yaml"
	case "xml", "application/xml", "text/xml":
		return "xml"
	case "", "text", "txt", "text/plain":
		return "text"
	default:
		return ""
	}
}

// Document preserves templates for fields that require context-specific escaping.
func Document(label string, data []byte) (any, error) {
	if len(data) > maxSize {
		return nil, fmt.Errorf("resource exceeds %d bytes", maxSize)
	}
	switch Format(label) {
	case "json":
		return decodeJSON(data)
	case "yaml":
		return decodeYAML(data)
	default:
		return nil, errors.New("expected a JSON or YAML document")
	}
}

// Expectation preserves the boundary between fixture matchers and data
// substituted at runtime, including values taken from previous responses.
func Expectation(root, name string, lookup Lookup) (any, error) {
	value, err := Structured(root, name)
	if err != nil {
		return nil, err
	}
	value, err = render(value, lookup, 0, true)
	if err != nil {
		return nil, fmt.Errorf("fixture %q: %w", name, err)
	}
	return value, nil
}

// Decode reads JSON responses without interpreting their contents as templates.
func Decode(data []byte) (any, error) { return decodeJSON(data) }

// DecodeYAML reads YAML responses without interpreting their contents as templates.
func DecodeYAML(data []byte) (any, error) { return decodeYAML(data) }

// Parse uses the same codecs for files and Doc Strings.
func Parse(label string, data []byte, lookup Lookup) (string, any, error) {
	if len(data) > maxSize {
		return "", nil, fmt.Errorf("resource exceeds %d bytes", maxSize)
	}
	var value any
	var err error
	format := Format(label)
	switch format {
	case "json":
		value, err = decodeJSON(data)
	case "yaml":
		value, err = decodeYAML(data)
	case "xml":
		v, err := renderXML(data, func(s string) (string, error) { return String(s, lookup) })
		return "xml", v, err
	case "text":
		if err := checkUTF8(data); err != nil {
			return "", nil, err
		}
		v, err := String(string(data), lookup)
		return "text", v, err
	default:
		return "", nil, fmt.Errorf("unsupported resource format %q", label)
	}
	if err != nil {
		return "", nil, err
	}
	value, err = Render(value, lookup)
	return format, value, err
}
