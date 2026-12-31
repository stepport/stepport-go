package main

import (
	"errors"
	"regexp"
	"strings"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/config"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/pattern"
)

// Only fixed explanations cross the diagnostic boundary. Never return parser
// errors, URLs, file names, values from the feature or configuration secrets.
type strictIssue struct {
	message  string
	deferred bool
}

type strictChecker struct {
	strict   bool
	root     string
	patterns map[string]*regexp.Regexp
	optional map[string]optionalCheck
	client   struct {
		BaseURL         string                    `yaml:"baseURL"`
		Headers         map[string]string         `stepport:"template"`
		Endpoints       map[string]map[string]any `stepport:"template"`
		Timeout         any
		FollowRedirects any `yaml:"followRedirects"`
	}
	mock struct {
		Providers map[string]struct{ Type, URL string }
		Mocks     map[string]fixture.YAMLValue `stepport:"template"`
	}
	assertions struct {
		Wait     any
		Fixtures map[string]stepport.MatchOptions
	}
	strictState
}

// Load only after the registered extensions have validated the configuration.
// Reuse the core's overrides and template escaping without invoking any hooks.
func newStrictChecker(path string, suite *stepport.Suite, available map[string]catalogueDefinition) (*strictChecker, error) {
	c := &strictChecker{patterns: make(map[string]*regexp.Regexp), optional: make(map[string]optionalCheck)}
	cfg, err := config.Load(path)
	if err != nil || cfg.Decode("httpclient", &c.client) != nil || cfg.Decode("httpmock", &c.mock) != nil {
		return nil, errors.New("cannot inspect the validated HTTP configuration")
	}
	c.root = cfg.Fixtures
	forms, err := suite.Catalogue()
	if err != nil {
		return nil, errors.New("cannot load step patterns")
	}
	var usesFixtureOptions bool
	for _, f := range forms {
		re, err := pattern.Compile(f.Pattern)
		if err != nil {
			return nil, errors.New("invalid step pattern")
		}
		c.patterns[f.ID] = re
		if def, ok := available[f.Owner]; ok {
			c.optional[f.ID] = def.check
			usesFixtureOptions = usesFixtureOptions || def.usesFixtureOptions
		}
	}
	if usesFixtureOptions && cfg.Decode("assertions", &c.assertions) != nil {
		return nil, errors.New("cannot inspect the validated assertion configuration")
	}
	c.reset()
	return c, nil
}

// A compiled pickle has its own Background, bindings and response history.
// Track availability only. No step executes and a capture never has a value.
type strictState struct {
	// Presence means started. True means a unique RabbitMQ delivery is possible.
	observers                             map[string]bool
	s3Objects                             map[string]s3Selection
	keys, active, observed, named         map[string]bool
	streams, streamFormats                map[string]string
	name, attemptName                     string
	overrides                             map[string]bool
	query, dynamicHeader                  bool
	response, attempt, download, deferred bool
	group                                 int
}

func (c *strictChecker) reset() {
	c.strictState = strictState{
		observers: make(map[string]bool),
		s3Objects: make(map[string]s3Selection),
		keys:      make(map[string]bool), active: make(map[string]bool),
		observed: make(map[string]bool), named: make(map[string]bool),
		streams: make(map[string]string), streamFormats: make(map[string]string),
		overrides: make(map[string]bool),
	}
}

// check runs after the grammar and argument shape checks for the same step.
func (c *strictChecker) check(id string, step *godog.Step) strictIssue {
	re := c.patterns[id]
	if re == nil {
		return strictIssue{message: "unknown built-in step"}
	}
	values, err := pattern.Values(re, step.Text)
	if err != nil {
		return strictIssue{message: "invalid step arguments"}
	}
	c.deferred = false
	if check := c.optional[id]; check != nil {
		return check(c, id, values)
	}
	if msg := c.limits(id, values); msg != "" {
		return strictIssue{message: msg}
	}
	if msg := c.inspect(id, values, step); msg != "" {
		return strictIssue{message: msg}
	}
	if c.deferred {
		return strictIssue{message: "dynamic values require scenario execution", deferred: true}
	}
	return strictIssue{}
}

// A dynamic input cannot establish that a literal file or alias exists.
func (c *strictChecker) dynamic(value string) bool {
	if strings.Contains(value, "${") {
		c.deferred = true
		return true
	}
	return false
}

// Only call this for slots which actually interpolate. In particular an
// escaped dollar, a JSONPath or a literal matcher is not a scenario read.
func (c *strictChecker) references(text string) string {
	if !strings.Contains(text, "${") {
		return ""
	}
	_, err := fixture.String(text, func(ref string) (any, error) {
		c.deferred = true
		if !strings.HasPrefix(ref, "env.") && !strings.HasSuffix(ref, "()") {
			key, _, _ := strings.Cut(ref, ".")
			key, _, _ = strings.Cut(key, "[")
			if !c.keys[key] {
				return nil, errors.New("missing key")
			}
		}
		return "", nil
	})
	if err != nil {
		return "check the placeholder and define its scenario value before use"
	}
	return ""
}

// Walk only parsed template strings. Raw YAML may include comments and JSON
// escapes can conceal a placeholder until the document has been decoded.
func (c *strictChecker) template(value any) string {
	switch v := value.(type) {
	case string:
		return c.references(v)
	case []any:
		for _, item := range v {
			if msg := c.template(item); msg != "" {
				return msg
			}
		}
	case map[string]any:
		for key, item := range v {
			if msg := c.references(key); msg != "" {
				return msg
			}
			if msg := c.template(item); msg != "" {
				return msg
			}
		}
	}
	return ""
}

func (c *strictChecker) body(label string, data []byte) string {
	switch fixture.Format(label) {
	case "json", "yaml":
		value, err := fixture.Document(label, data)
		if err != nil {
			return "expected a valid JSON or YAML document"
		}
		return c.template(value)
	case "text":
		return c.references(string(data))
	case "xml":
		// The XML codec interprets placeholders only in attributes and text.
		c.dynamic(string(data))
	}
	return ""
}

func (c *strictChecker) inspect(id string, v []string, step *godog.Step) string {
	if step.Argument != nil && step.Argument.DataTable != nil {
		if msg := c.table(id, step.Argument.DataTable); msg != "" {
			return msg
		}
	}
	if strings.HasPrefix(id, "httpmock.") {
		if msg := c.mockStep(id, v, step); msg != "" {
			return msg
		}
	} else if strings.HasPrefix(id, "httpclient.") {
		if msg := c.clientStep(id, v, step); msg != "" {
			return msg
		}
	}
	switch id {
	case "httpclient.contract":
		// An OpenAPI document is static. Its examples are not templates.
		return c.file(v[1], true)
	case "httpclient.sendFile", "httpclient.pages", "httpmock.request", "httpmock.everyRequest", "httpclient.body",
		"httpmock.attemptRequest", "httpmock.attemptBody", "httpmock.attemptParts", "httpmock.saveFieldMatching", "httpmock.saveHeaderMatching":
		index := len(v) - 1
		if id == "httpclient.pages" || strings.HasSuffix(id, "Matching") {
			index--
		}
		if msg := c.file(v[index], false); msg != "" {
			return msg
		}
	case "httpclient.header", "httpclient.headerAt", "httpclient.headerDifferent", "httpclient.cookie", "httpclient.cookieAttribute",
		"httpclient.eventType", "httpclient.eventID", "httpclient.downloadDigest",
		"httpclient.field", "httpclient.streamField", "httpclient.streamHeader", "httpclient.streamTrailer", "httpclient.downloadHeader",
		"httpmock.header", "httpmock.field", "httpmock.attemptHeader", "httpmock.everyHeader", "httpmock.eventually", "httpmock.never":
		return c.references(v[len(v)-1])
	case "httpclient.streamEvent":
		if msg := c.references(v[1]); msg != "" {
			return msg
		}
		return c.references(v[2])
	case "httpmock.windowExact", "httpmock.windowMinimum", "httpmock.windowMaximum":
		return c.references(v[1])
	case "httpclient.sendInline":
		doc := step.Argument.DocString
		return c.body(doc.MediaType, []byte(doc.Content))
	}
	switch id {
	case "context.uuid", "httpclient.save", "httpclient.saveHeader", "httpclient.downloadSaveHeader", "httpmock.save", "httpmock.saveHeaderMatching", "httpmock.saveFieldMatching":
		key := v[len(v)-1]
		if !c.dynamic(key) && (strings.TrimSpace(key) != key || strings.ContainsAny(key, ".[]")) {
			return "expected a top-level scenario key"
		}
		c.keys[key] = true
		c.deferred = true
	}
	return ""
}
