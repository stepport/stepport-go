package config

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/stepport/stepport-go/internal/redact"
	"go.yaml.in/yaml/v3"
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (c *Config) expand(node *yaml.Node, path, env string, sensitive bool, used map[string]bool) error {
	switch node.Kind {
	case yaml.MappingNode:
		keys := make(map[string]bool)
		for i := 0; i < len(node.Content); i += 2 {
			k := node.Content[i]
			if k.Kind != yaml.ScalarNode || k.ShortTag() != "!!str" || k.Value == "" {
				return c.invalid(k, path, "expected a nonempty string key")
			}
			name := k.Value
			field, separator := name, "_"
			if path != "" {
				field, separator = path+"."+name, "__"
			}
			if keys[name] {
				return c.invalid(k, field, "duplicate key")
			}
			keys[name] = true
			override := env + separator + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
			if err := c.expand(node.Content[i+1], field, override, sensitive || redact.SensitiveKey(name), used); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		for i, child := range node.Content {
			if err := c.expand(child, fmt.Sprintf("%s[%d]", path, i), fmt.Sprintf("%s__%d", env, i), sensitive, used); err != nil {
				return err
			}
		}
	case yaml.ScalarNode:
		if value, ok := os.LookupEnv(env); ok {
			if used[env] {
				return c.invalid(node, path, "ambiguous environment override "+env)
			}
			used[env] = true
			node.SetString(value)
			c.dynamic[node] = true
			c.secret(value)
		} else if strings.Contains(node.Value, "${env.") {
			if err := c.interpolate(node, path); err != nil {
				return err
			}
		}
		c.collect(node.Value, sensitive)
	default:
		return c.invalid(node, path, "aliases are unsupported")
	}
	return nil
}

func (c *Config) interpolate(node *yaml.Node, path string) error {
	rest := node.Value
	var out strings.Builder
	for {
		prefix, ref, found := strings.Cut(rest, "${env.")
		out.WriteString(prefix)
		if !found {
			break
		}
		name, tail, closed := strings.Cut(ref, "}")
		if !closed || !envName.MatchString(name) {
			return c.invalid(node, path, "invalid environment reference")
		}
		value, ok := os.LookupEnv(name)
		if !ok {
			return c.invalid(node, path, "missing environment variable "+name)
		}
		c.dynamic[node] = node.Value == "${env."+name+"}"
		c.secret(value)
		out.WriteString(value)
		rest = tail
	}
	node.SetString(out.String())
	return nil
}

func (c *Config) secret(value string) {
	if value != "" {
		c.secrets = append(c.secrets, value)
	}
}

func (c *Config) collect(value string, sensitive bool) {
	if sensitive {
		c.secret(value)
		if _, token, ok := strings.Cut(value, " "); ok {
			c.secret(token)
		}
	}
	if !strings.Contains(value, "://") && !strings.Contains(value, "?") {
		return
	}
	u, err := url.Parse(value)
	if err != nil {
		return
	}
	if u.User != nil {
		c.secret(u.User.Username())
		password, _ := u.User.Password()
		c.secret(password)
	}
	for name, values := range u.Query() {
		if redact.SensitiveKey(name) {
			for _, v := range values {
				c.secret(v)
			}
		}
	}
}
