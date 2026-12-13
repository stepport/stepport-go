// Package config loads one StepPort configuration before scenario execution.
package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	Fixtures string

	path      string
	root      *yaml.Node
	claimed   map[string]bool
	dynamic   map[*yaml.Node]bool
	templates map[*yaml.Node]string
	secrets   []string
}

// Load reserves fixtures for the core. Extension schemas are checked by Decode.
func Load(path string) (*Config, error) {
	c := &Config{
		path:      path,
		root:      &yaml.Node{},
		claimed:   map[string]bool{"fixtures": true},
		dynamic:   make(map[*yaml.Node]bool),
		templates: make(map[*yaml.Node]string),
	}
	if path == "" {
		return c, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	d := yaml.NewDecoder(file)
	var doc yaml.Node
	if err := d.Decode(&doc); err != nil {
		// Parser errors can quote the input. Keep only the line number.
		location := regexp.MustCompile(`line [0-9]+`).FindString(err.Error())
		if location == "" {
			location = "line 1"
		}
		return nil, fmt.Errorf("%s: %s: expected a valid YAML document", path, location)
	}
	if err := d.Decode(&yaml.Node{}); err != io.EOF {
		return nil, fmt.Errorf("%s: expected a single YAML document", path)
	}
	c.root = doc.Content[0]
	if c.root.Kind != yaml.MappingNode {
		return nil, c.invalid(c.root, "root", "expected a mapping")
	}
	if err := c.expand(c.root, "", "STEPPORT", false, make(map[string]bool)); err != nil {
		return nil, err
	}
	for pair := range slices.Chunk(c.root.Content, 2) {
		key, v := pair[0].Value, pair[1]
		if key == "fixtures" {
			if v.ShortTag() != "!!str" || v.Kind != yaml.ScalarNode {
				return nil, c.invalid(v, key, "expected a string")
			}
			c.Fixtures = v.Value
		}
	}
	return c, nil
}

func (c *Config) invalid(n *yaml.Node, field, reason string) error {
	return fmt.Errorf("%s:%d:%d: %s: %s", c.path, n.Line, n.Column, field, reason)
}

// Decode populates an extension-owned struct, leaving absent fields unchanged.
func (c *Config) Decode(section string, target any) error {
	v := reflect.ValueOf(target)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return errors.New("configuration target must be a non-nil pointer to a struct")
	}
	if c.claimed[section] {
		return fmt.Errorf("configuration section %q already claimed", section)
	}
	for pair := range slices.Chunk(c.root.Content, 2) {
		if pair[0].Value != section {
			continue
		}
		node := pair[1]
		if err := c.check(node, v.Elem().Type(), section); err != nil {
			return err
		}
		if err := node.Decode(target); err != nil {
			return c.invalid(node, section, "invalid value")
		}
		c.claimed[section] = true
		break
	}
	return nil
}

// Validate rejects sections left over after all extensions have registered.
func (c *Config) Validate() error {
	for pair := range slices.Chunk(c.root.Content, 2) {
		key := pair[0]
		if !c.claimed[key.Value] {
			return c.invalid(key, key.Value, "unknown section")
		}
	}
	return nil
}

func (c *Config) Secrets() []string { return slices.Clone(c.secrets) }

// yaml.Node.Decode accepts unknown fields and silently coerces some scalars.
// Verify the shape before decoding to retain original paths and coordinates.
func (c *Config) check(n *yaml.Node, t reflect.Type, path string) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	// An extension with its own YAML decoder owns the shape of this subtree.
	// Decode calls it once, after the common key and environment checks.
	if reflect.PointerTo(t).Implements(reflect.TypeFor[yaml.Unmarshaler]()) {
		return nil
	}
	switch t.Kind() {
	case reflect.Interface:
		if t.NumMethod() == 0 {
			return nil
		}
	case reflect.Struct, reflect.Map:
		if n.Kind != yaml.MappingNode {
			return c.invalid(n, path, "expected a mapping")
		}
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			child := path + "." + key.Value
			field, templated := lookup(t, key.Value)
			if field == nil {
				return c.invalid(key, child, "unknown field")
			}
			if templated {
				c.prepareTemplate(n.Content[i+1])
			}
			if err := c.check(n.Content[i+1], field, child); err != nil {
				return err
			}
		}
		return nil
	case reflect.Slice, reflect.Array:
		if n.Kind != yaml.SequenceNode {
			return c.invalid(n, path, "expected a sequence")
		}
		for i, elem := range n.Content {
			if err := c.check(elem, t.Elem(), fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
		return nil
	}
	if n.Kind != yaml.ScalarNode {
		return c.invalid(n, path, "expected a scalar")
	}
	if c.dynamic[n] && t.Kind() != reflect.String {
		// Resolve a scalar only. Environment text cannot inject YAML structure.
		n.Tag, n.Style = "", 0
	}
	tag := n.ShortTag()
	if tag == "!!null" || (t.Kind() == reflect.String && tag != "!!str") ||
		(t.Kind() == reflect.Bool && tag != "!!bool") ||
		(tag == "!!float" && t.Kind() != reflect.Float32 && t.Kind() != reflect.Float64) ||
		n.Decode(reflect.New(t).Interface()) != nil {
		return c.invalid(n, path, "expected "+t.String())
	}
	return nil
}

func lookup(t reflect.Type, key string) (reflect.Type, bool) {
	if t.Kind() == reflect.Map {
		if t.Key().Kind() != reflect.String {
			return nil, false
		}
		return t.Elem(), false
	}
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if name == "" {
			name = strings.ToLower(f.Name)
		}
		if f.IsExported() && name != "-" && key == name {
			return f.Type, f.Tag.Get("stepport") == "template"
		}
	}
	return nil, false
}
