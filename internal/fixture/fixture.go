// Package fixture parses resources before expanding their values.
package fixture

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxSize = 1 << 20

// Load confines reads to regular files under root, even through symlinks.
func Load(root, name string, lookup Lookup) (string, any, error) {
	if root == "" {
		return "", nil, errors.New("configure a fixtures directory before using files")
	}
	if !filepath.IsLocal(name) || strings.Contains(name, `\`) || strings.Contains(name, ":") {
		return "", nil, fmt.Errorf("fixture %q must be relative to the fixture directory", name)
	}
	for dir := range strings.SplitSeq(name, "/") {
		if dir == ".." {
			return "", nil, fmt.Errorf("fixture %q contains a parent path", name)
		}
	}
	tree, err := os.OpenRoot(root)
	if err != nil {
		return "", nil, fmt.Errorf("open fixture %q: %w", name, err)
	}
	defer tree.Close()
	info, err := tree.Stat(name)
	if err != nil {
		return "", nil, fmt.Errorf("open fixture %q: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("fixture %q must be a regular file", name)
	}
	file, err := tree.Open(name)
	if err != nil {
		return "", nil, fmt.Errorf("open fixture %q: %w", name, err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		return "", nil, fmt.Errorf("read fixture %q: %w", name, err)
	}
	ext := strings.TrimPrefix(filepath.Ext(name), ".")
	if ext == "" {
		return "", nil, fmt.Errorf("fixture %q has no format extension", name)
	}
	format, v, err := Parse(ext, data, lookup)
	if err != nil {
		return "", nil, fmt.Errorf("fixture %q: %w", name, err)
	}
	return format, v, nil
}

// Decode reads JSON responses without interpreting their contents as templates.
func Decode(data []byte) (any, error) { return decodeJSON(data) }

// Parse uses the same codecs for files and Doc Strings.
func Parse(label string, data []byte, lookup Lookup) (string, any, error) {
	if len(data) > maxSize {
		return "", nil, fmt.Errorf("resource exceeds %d bytes", maxSize)
	}
	var value any
	var err error
	var format string
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "json", "application/json":
		format = "json"
		value, err = decodeJSON(data)
	case "yml", "yaml", "application/yaml", "text/yaml":
		format = "yaml"
		value, err = decodeYAML(data)
	case "xml", "application/xml", "text/xml":
		v, err := renderXML(data, func(s string) (string, error) { return String(s, lookup) })
		return "xml", v, err
	case "", "text", "txt", "text/plain":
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
