package httpcontract

import (
	"errors"
	"fmt"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

// Response describes the selected buffered exchange. No resolved URL,
// payload, response field name or header value may appear in diagnostics.
type Response struct {
	Method, Address string
	Status          int
	Header          http.Header
	Body            []byte
}

// Check selects an explicit operation, exact status and JSON media type.
// Load the document as data, without evaluating scenario templates.
func Check(root, file, id string, r Response) error {
	if !identifier.MatchString(id) {
		return errors.New("invalid HTTP operation ID")
	}
	document, err := fixture.Structured(root, file)
	if err != nil {
		return fmt.Errorf("operation %s: cannot read local OpenAPI document", id)
	}
	doc, _ := document.(object)
	if err := validate(doc, id, r); err != nil {
		return fmt.Errorf("operation %s: %w", id, err)
	}
	return nil
}

func validate(doc object, id string, r Response) error {
	if doc["openapi"] != "3.1.0" {
		return errors.New("expected OpenAPI 3.1.0")
	}
	if dialect, ok := doc["jsonSchemaDialect"]; ok && dialect != "https://json-schema.org/draft/2020-12/schema" && dialect != "https://spec.openapis.org/oas/3.1/dialect/base" {
		return errors.New("unsupported schema dialect")
	}
	op, err := operation(doc, id, r)
	if err != nil {
		return err
	}
	responses, _ := op["responses"].(object)
	def, ok := responses[strconv.Itoa(r.Status)].(object)
	if !ok {
		return fmt.Errorf("no response for status %d", r.Status)
	}
	if !only(def, "description", "headers", "content") {
		return errors.New("unsupported response definition")
	}
	components, _ := doc["components"].(object)
	schemas, _ := components["schemas"].(object)
	c := compiler{definitions: schemas, remaining: 4096, active: map[string]bool{}}
	if raw, exists := def["headers"]; exists {
		fields, ok := raw.(object)
		if !ok {
			return errors.New("invalid response header declarations")
		}
		if err := c.headers(fields, r.Header); err != nil {
			return err
		}
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	content, _ := def["content"].(object)
	selected, ok := content[media].(object)
	isJSON := media == "application/json" || (strings.HasPrefix(media, "application/") && strings.HasSuffix(media, "+json"))
	if err != nil || len(r.Header.Values("Content-Type")) != 1 || !ok || !isJSON {
		return errors.New("unexpected response media type")
	}
	if !only(selected, "schema") {
		return errors.New("unsupported media definition")
	}
	schema, err := c.compile(selected["schema"], 0)
	if err != nil {
		return fmt.Errorf("response schema: %w", err)
	}
	body, err := fixture.Decode(r.Body)
	if err != nil {
		return errors.New("$: invalid JSON response")
	}
	return schema.check(body, "$")
}

func operation(doc object, id string, r Response) (object, error) {
	paths, _ := doc["paths"].(object)
	var selected object
	var method, template string
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		item, _ := paths[path].(object)
		for _, verb := range []string{"get", "post", "put", "patch", "delete", "options", "head", "trace"} {
			op, _ := item[verb].(object)
			if op["operationId"] != id {
				continue
			}
			if selected != nil {
				return nil, errors.New("ambiguous operation ID")
			}
			selected, method, template = op, strings.ToUpper(verb), path
		}
	}
	if selected == nil {
		return nil, errors.New("unknown operation ID")
	}
	target, err := url.Parse(r.Address)
	if err != nil || method != r.Method || !matchesPath(template, target.EscapedPath()) {
		return nil, errors.New("request method or path mismatch")
	}
	return selected, nil
}

func matchesPath(pattern, path string) bool {
	want, got := strings.Split(pattern, "/"), strings.Split(path, "/")
	if len(want) != len(got) || !strings.HasPrefix(pattern, "/") {
		return false
	}
	for i, segment := range want {
		if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") && len(segment) > 2 && identifier.MatchString(segment[1:len(segment)-1]) && got[i] != "" {
			continue
		}
		if segment != got[i] {
			return false
		}
	}
	return true
}

func (c *compiler) headers(fields object, actual http.Header) error {
	seen := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		def, ok := fields[name].(object)
		key := http.CanonicalHeaderKey(name)
		if !ok || !httpconfig.Token(key) || seen[key] || !only(def, "description", "required", "schema") {
			return errors.New("invalid or duplicate response header declaration")
		}
		seen[key] = true
		required, isBool := def["required"].(bool)
		if _, defined := def["required"]; defined && !isBool {
			return errors.New("invalid header requirement")
		}
		rule, err := c.compile(def["schema"], 0)
		if err != nil || rule.kind != "string" {
			return errors.New("expected a supported string header schema")
		}
		values := actual.Values(key)
		if len(values) == 0 && !required {
			continue
		}
		if len(values) != 1 {
			return fmt.Errorf("header %s: expected one value", key)
		}
		if err := rule.check(values[0], "header "+key); err != nil {
			return err
		}
	}
	return nil
}
