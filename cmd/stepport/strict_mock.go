package main

import (
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go/internal/fixture"
)

const badFixture = "cannot read a regular fixture under the configured fixtures directory"

// Use the same root confinement as execution, including for symbolic links.
// Skip template handling for raw multipart files and OpenAPI documents.
func (c *strictChecker) file(path string, raw bool) string {
	if c.dynamic(path) {
		return ""
	}
	file, err := fixture.Open(c.root, path)
	if err != nil {
		return badFixture
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return badFixture
	}
	if info.Size() > 1<<20 {
		return "fixture exceeds 1 MiB"
	}
	if raw {
		return ""
	}
	label := strings.TrimPrefix(filepath.Ext(path), ".")
	if label == "" || fixture.Format(label) == "" {
		return "expected a supported fixture extension"
	}
	data, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return badFixture
	}
	return c.body(label, data)
}

func (c *strictChecker) mockStep(id string, v []string, step *godog.Step) string {
	name := v[0]
	switch id {
	case "httpmock.enable", "httpmock.enableInline", "httpmock.define":
		if c.dynamic(name) {
			return ""
		}
		if c.active[name] {
			return "HTTP mock already enabled in this scenario"
		}
		c.active[name] = true
		return c.definition(id, name, step)
	case "httpmock.observe", "httpmock.silent", "httpmock.matched", "httpmock.only":
		if c.dynamic(name) {
			return ""
		}
		provider, ok := c.mock.Providers[name]
		if !ok {
			return "unknown HTTP provider"
		}
		// Observation is scoped to the admin endpoint, including aliases.
		u, err := url.Parse(provider.URL)
		if err != nil {
			return "invalid HTTP provider"
		}
		port := ":80"
		if u.Scheme == "https" {
			port = ":443"
		}
		key := u.Scheme + "://" + strings.TrimSuffix(strings.ToLower(u.Host), port) + strings.TrimRight(u.EscapedPath(), "/")
		if id == "httpmock.observe" {
			if c.observed[key] {
				return "HTTP provider already observed in this scenario"
			}
			c.observed[key] = true
		} else if !c.observed[key] {
			return "start observing the HTTP provider before checking its traffic"
		}
		if id != "httpmock.only" {
			return ""
		}
		name = v[1]
	case "httpmock.saveHeaderMatching", "httpmock.saveFieldMatching":
		name = v[1]
	case "httpmock.before":
		if !c.active[v[1]] && !c.dynamic(v[1]) {
			return "enable both HTTP mocks before checking call order"
		}
		if name == v[1] {
			return "use two distinct HTTP mocks for call order"
		}
	}
	if !c.active[name] && !c.dynamic(name) {
		return "enable the HTTP mock before inspecting it"
	}
	return ""
}

func (c *strictChecker) definition(id, name string, step *godog.Step) string {
	configured, exists := c.mock.Mocks[name]
	def, _ := configured.Value.(map[string]any)
	if id == "httpmock.define" {
		if exists {
			return "an inline definition cannot replace a configured HTTP mock"
		}
	} else {
		if !exists {
			return "unknown HTTP mock, configure it or supply an inline definition"
		}
		if path, ok := def["file"].(string); ok {
			raw, err := fixture.Structured(c.root, path)
			if err != nil {
				return badFixture
			}
			def, _ = raw.(map[string]any)
		}
	}
	var inline any
	if id != "httpmock.enable" {
		doc := step.Argument.DocString
		value, err := fixture.Document(doc.MediaType, []byte(doc.Content))
		if err != nil {
			return "invalid mock Doc String"
		}
		if id == "httpmock.define" {
			def, _ = value.(map[string]any)
		} else {
			inline = value
		}
	}
	provider, _ := def["provider"].(string)
	if _, ok := c.mock.Providers[provider]; !ok && !c.dynamic(provider) {
		return "expected a configured HTTP provider for the mock"
	}
	if msg := c.template(def["request"]); msg != "" {
		return msg
	}
	replies, _ := def["responses"].([]any)
	if reply, ok := def["response"]; ok {
		replies = []any{reply}
	}
	if id == "httpmock.enableInline" {
		if len(replies) > 0 {
			return "inline response requires a mock without configured responses"
		}
		replies = []any{inline}
	}
	if len(replies) == 0 {
		return "configure a mock response or supply a response Doc String"
	}
	for _, item := range replies {
		reply, _ := item.(map[string]any)
		if msg := c.template(item); msg != "" {
			return msg
		}
		if file, ok := reply["bodyFile"].(string); ok {
			if msg := c.file(file, false); msg != "" {
				return msg
			}
		}
		if code, ok := reply["status"]; ok && !c.dynamic(fmt.Sprint(code)) {
			if msg := strictStatus(fmt.Sprint(code)); msg != "" {
				return msg
			}
		}
	}
	return ""
}
