package main

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/commandfixture"
	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/selector"
)

// A suite can register stricter budgets and choose either capability. Track
// only what the selected scenario establishes, never an actual delivery.
func (c *strictChecker) rabbitMQ(id string, v []string) strictIssue {
	name := v[0]
	if !storageName.MatchString(name) {
		return strictIssue{message: "expected a RabbitMQ observer or destination name with 1 to 63 identifier characters"}
	}
	selected, started := c.observers[name]
	if c.strict && id != "rabbitmq.observe" && id != "rabbitmq.send" && !started {
		return strictIssue{message: "start the named RabbitMQ observer in this scenario before using it"}
	}
	switch id {
	case "rabbitmq.observe":
		if c.strict && started {
			return strictIssue{message: "start each RabbitMQ observer only once per scenario"}
		}
		c.observers[name] = false
		return strictIssue{deferred: true, message: "run the registered Go suite to verify the observer binding and live topology"}
	case "rabbitmq.match", "rabbitmq.count":
		window := v[1]
		if id == "rabbitmq.match" {
			window = v[2]
		}
		if d, err := time.ParseDuration(window); err != nil || d <= 0 || d > time.Minute {
			return strictIssue{message: "expected a positive RabbitMQ duration of at most 1m"}
		}
		if id == "rabbitmq.match" {
			if msg := c.rabbitMQFixture(v[1], false); msg != "" {
				return strictIssue{message: msg}
			}
			c.observers[name] = true
		} else {
			n, err := strconv.Atoi(v[2])
			if err != nil || n > 4096 {
				return strictIssue{message: "expected a RabbitMQ delivery count from 0 to 4096"}
			}
			c.observers[name] = n == 1
		}
		return strictIssue{deferred: true, message: "run the registered Go suite to verify the observer limits, route and actual deliveries"}
	case "rabbitmq.capture":
		if _, err := stepport.JSONPath(nil, v[1]); err != nil {
			return strictIssue{message: "expected a valid RabbitMQ JSONPath selector"}
		}
		if !possibleEventPath(v[1]) {
			return strictIssue{message: "expected a JSONPath that can select one field of the RabbitMQ event envelope"}
		}
		if !storageKey(v[2]) {
			return strictIssue{message: "expected a top-level scenario key for capture"}
		}
		if c.strict && !selected {
			return strictIssue{message: "match an event or verify a count of one on this observer before capture"}
		}
		c.keys[v[2]] = true
		return strictIssue{deferred: true, message: "run the registered Go suite to verify one delivery and one non-null field"}
	case "rabbitmq.send":
		if msg := c.rabbitMQFixture(v[1], true); msg != "" {
			return strictIssue{message: msg}
		}
		return strictIssue{deferred: true, message: "run the registered Go suite to verify the command destination, routing, confirmation and consumer effect"}
	}
	return strictIssue{message: "unknown RabbitMQ step"}
}

// The event envelope and its properties have fixed members. The body may
// be any JSON value, and the broker supplies the actual application headers.
func possibleEventPath(path string) bool {
	if path == "$" {
		return true
	}
	name, tail, wildcard, ok := selector.ObjectChild(path[1:])
	if !ok {
		return false
	}
	if wildcard {
		// A bare wildcard selects all five members. A subsequent segment
		// might select a single field from the unknown body.
		return tail != ""
	}
	switch name {
	case "body":
		return true
	case "exchange", "routingKey":
		return tail == ""
	case "headers":
		if tail == "" {
			return true
		}
		_, _, _, ok := selector.ObjectChild(tail)
		return ok
	case "properties":
		if tail == "" {
			return true
		}
		property, rest, _, ok := selector.ObjectChild(tail)
		return ok && rest == "" && slices.Contains([]string{"messageId", "correlationId", "contentType", "type"}, property)
	}
	return false
}

func (c *strictChecker) rabbitMQFixture(name string, command bool) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".json", ".yaml", ".yml":
	default:
		return "expected a RabbitMQ JSON or YAML fixture"
	}
	doc, err := fixture.Structured(c.root, name)
	if err != nil {
		if diagnostic.From(err).Category == diagnostic.Reference {
			return badFixture
		}
		return "expected a valid RabbitMQ fixture of at most 1 MiB"
	}
	if !optionalDocument(doc, !command) {
		return "invalid RabbitMQ fixture placeholder or numeric range"
	}
	if c.strict {
		if msg := c.template(doc); msg != "" {
			return msg
		}
	}
	if command {
		return checkCommand(doc)
	}
	if !c.assertions.Fixtures[path.Clean(name)].Literal && !fixtureMatchers(doc, false) {
		return "invalid RabbitMQ event fixture matcher"
	}
	return ""
}

// A template can replace a whole object or produce a key. Check every
// literal member without resolving scenario values, functions or secrets.
func commandObject(value any, fields ...string) (map[string]any, bool) {
	if storageUnknownType(value) {
		return nil, true
	}
	obj, ok := value.(map[string]any)
	if !ok || len(fields) > 0 && len(obj) != len(fields) {
		return nil, false
	}
	if len(fields) > 0 {
		for key := range obj {
			if !canRenderOneOf(key, fields...) {
				return nil, false
			}
		}
	}
	return obj, true
}

func checkCommand(value any) string {
	const shape = "expected a RabbitMQ command with properties, headers and body objects only"
	root, ok := commandObject(value, "properties", "headers", "body")
	if !ok {
		return shape
	}
	if body, known := root["body"]; known {
		if _, ok := commandObject(body); !ok {
			return shape
		}
	}
	if v, known := root["properties"]; known {
		const properties = "expected RabbitMQ command messageId, correlationId, type and application/json contentType"
		props, ok := commandObject(v, "messageId", "correlationId", "type", "contentType")
		if !ok {
			return properties
		}
		for name, field := range props {
			s, ok := field.(string)
			if !ok || !possibleProperty(name, s) {
				return properties
			}
		}
	}
	if v, known := root["headers"]; known {
		const headers = "expected up to 16 typed RabbitMQ command headers within 2 KiB"
		table, ok := commandObject(v)
		if !ok || len(table) > commandfixture.MaxHeaders {
			return headers
		}
		size := 4 // AMQP table length prefix.
		for name, field := range table {
			key, _ := fixture.String(name, storageReference)
			// A leading placeholder can supply a first letter. One after x
			// can separate it from a hyphen. Charge at least one extra byte
			// only when the remaining literal is not already a legal name.
			if !commandfixture.HeaderName(key) {
				canPrefix := strings.HasPrefix(name, "${") || strings.HasPrefix(strings.ToLower(name), "x${")
				if !canPrefix || !commandfixture.HeaderName("_"+key) {
					return headers
				}
				size++
			}
			width, ok := commandHeaderWidth(field)
			size += len(key) + 2 + width // short string length and field type.
			if !ok || size > commandfixture.MaxHeaderBytes {
				return headers
			}
		}
	}
	return ""
}

// A template can only produce one of the required literals if its fixed
// fragments occur in order. Decoded fixtures cannot contain a non-UTF-8
// byte, so use one to separate fragments without resolving any bindings.
func canRenderOneOf(text string, allowed ...string) bool {
	pattern, _ := fixture.String(text, func(string) (any, error) { return "\xff", nil })
	parts := strings.Split(pattern, "\xff")
	if len(parts) == 1 {
		return slices.Contains(allowed, pattern)
	}
	return slices.ContainsFunc(allowed, func(required string) bool {
		rest, ok := strings.CutPrefix(required, parts[0])
		if !ok {
			return false
		}
		for _, part := range parts[1 : len(parts)-1] {
			_, rest, ok = strings.Cut(rest, part)
			if !ok {
				return false
			}
		}
		return strings.HasSuffix(rest, parts[len(parts)-1])
	})
}

// Preserve control bytes and minimum lengths in interpolated properties.
// A placeholder can make an otherwise blank value nonempty if it fits.
func possibleProperty(name, s string) bool {
	if name == "contentType" {
		return canRenderOneOf(s, "application/json")
	}
	text, _ := fixture.String(s, storageReference)
	if dynamic, _ := storageTemplate(s); dynamic && strings.TrimSpace(text) == "" {
		text += "_"
	}
	return commandfixture.ShortString(text)
}

// Bound the known part of the encoded header. A whole placeholder may
// resolve to a native integer, but interpolation always produces text.
func commandHeaderWidth(value any) (int, bool) {
	field, ok := commandObject(value, "type", "value")
	if !ok {
		return 0, false
	}
	kind, known := field["type"]
	if !known {
		return 0, true
	}
	name, ok := kind.(string)
	if !ok {
		return 0, false
	}
	// Include the fixed wire width even if the value is supplied by a template.
	widths := map[string]int{
		"void": 0, "bool": 1, "int8": 1, "int16": 2, "int32": 4, "int64": 8, "longstr": 4,
	}
	if dynamic, _ := storageTemplate(name); dynamic {
		return 0, canRenderOneOf(name, slices.Collect(maps.Keys(widths))...)
	}
	width, supported := widths[name]
	v, known := field["value"]
	if !known || storageUnknownType(v) {
		return width, supported
	}
	if s, ok := v.(string); ok {
		v, _ = fixture.String(s, storageReference)
	}
	encoded, ok := commandfixture.Header(name, v)
	if text, isText := encoded.(string); isText {
		width += len(text)
	}
	return width, supported && ok
}
