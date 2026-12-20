package httpmock

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

type definition struct {
	provider provider
	route    route
	replies  []reply
}

// Use the same strict schema for YAML configuration, files and Doc Strings.
// At registration (sc == nil) check the shape without reading scenario files
// or evaluating placeholders. Check the rendered definition before any I/O
// with the provider, including every response in a sequence.
func parseDefinition(value any, providers map[string]provider, sc *stepport.Scenario) (definition, error) {
	var d definition
	m, err := object(value, "file", "provider", "request", "response", "responses")
	if err != nil {
		return d, err
	}
	if raw, ok := m["file"]; ok {
		path, _ := raw.(string)
		if sc != nil || len(m) != 1 || path == "" || strings.Contains(path, "$") {
			return d, errors.New("file: expected a standalone, literal fixture path in the configuration")
		}
		return d, nil
	}
	name, _ := m["provider"].(string)
	if d.provider = providers[name]; d.provider == nil {
		return d, errors.New("provider: unknown provider")
	}
	d.route, err = parseRoute(m["request"], sc)
	if err != nil {
		return d, fmt.Errorf("request.%w", err)
	}
	one, single := m["response"]
	many, multiple := m["responses"]
	switch {
	case single && multiple:
		return d, errors.New("use either response or responses")
	case single:
		r, err := parseReply(one, sc)
		if err != nil {
			return d, fmt.Errorf("response.%w", err)
		}
		d.replies = []reply{r}
	case multiple:
		rows, _ := many.([]any)
		if len(rows) == 0 {
			return d, errors.New("responses: expected a nonempty list")
		}
		for i, row := range rows {
			r, err := parseReply(row, sc)
			if err != nil {
				return d, fmt.Errorf("responses[%d].%w", i, err)
			}
			d.replies = append(d.replies, r)
		}
	case sc != nil:
		return d, errors.New("missing response, use a response Doc String or configure a response")
	}
	if strings.EqualFold(d.route.Method, http.MethodHead) {
		for _, reply := range d.replies {
			if reply.Dribble != nil {
				return d, errors.New("dribble: HEAD has no response body")
			}
		}
	}
	return d, nil
}

func object(value any, allowed ...string) (map[string]any, error) {
	m, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("expected an object")
	}
	for _, key := range slices.Sorted(maps.Keys(m)) {
		if !slices.Contains(allowed, key) {
			return nil, fmt.Errorf("unknown field %q", key)
		}
		if m[key] == nil && key != "json" {
			return nil, fmt.Errorf("%s: unexpected null", key)
		}
	}
	return m, nil
}

func parseRoute(value any, sc *stepport.Scenario) (route, error) {
	var r route
	m, err := object(value, "method", "path", "query", "headers", "cookies", "json", "bodyText")
	if err != nil {
		return r, err
	}
	r.Method, _ = m["method"].(string)
	if !httpconfig.Token(r.Method) || strings.EqualFold(r.Method, "ANY") {
		return r, errors.New("method: expected a concrete HTTP method")
	}
	r.Path, _ = m["path"].(string)
	if !httpconfig.Path(r.Path) {
		return r, errors.New("path: expected an absolute path without query or fragment")
	}
	if sc != nil {
		// Escape each inserted path segment once, exactly as the client does.
		// Only the remaining fields use ordinary template expansion.
		r.Path, err = httpconfig.RequestPath(sc.Interpolate, r.Path)
		if err != nil {
			return r, fmt.Errorf("path: %w", err)
		}
		m = maps.Clone(m)
		delete(m, "path")
		rendered, err := sc.Render(m)
		if err != nil {
			return r, err
		}
		m = rendered.(map[string]any)
	}
	if r.Query, err = fields(m, "query"); err != nil {
		return r, err
	}
	if r.Headers, err = fields(m, "headers"); err != nil {
		return r, err
	}
	if r.Cookies, err = fields(m, "cookies"); err != nil {
		return r, err
	}
	if v, ok := m["json"]; ok {
		if v == nil || m["bodyText"] != nil {
			return r, errors.New("json: expected a non-null pattern without bodyText")
		}
		r.JSON = v
	}
	if raw, ok := m["bodyText"]; ok {
		text, ok := raw.(string)
		if !ok {
			return r, errors.New("bodyText: expected a string")
		}
		r.BodyText = &text
	}
	return r, nil
}

func fields(m map[string]any, key string) (map[string]string, error) {
	raw, exists := m[key]
	if !exists {
		return nil, nil
	}
	pairs, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: expected an object", key)
	}
	out := make(map[string]string, len(pairs))
	for name, raw := range pairs {
		value, ok := raw.(string)
		if !ok || strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("%s: expected named string values", key)
		}
		switch key {
		case "headers":
			if !httpconfig.Token(name) || !httpconfig.HeaderValue(value) {
				return nil, errors.New("headers: invalid name or value")
			}
			name = http.CanonicalHeaderKey(name)
			if _, dup := out[name]; dup {
				return nil, errors.New("headers: duplicate name")
			}
		case "cookies":
			if (&http.Cookie{Name: name, Value: value}).Valid() != nil {
				return nil, errors.New("cookies: invalid name or value")
			}
		}
		out[name] = value
	}
	return out, nil
}

// WireMock waits before each write. Bound both work and elapsed time and
// keep at least one millisecond per chunk after integer division.
type dribble struct {
	Chunks   int
	Duration time.Duration
}

func parseDribble(value any) (*dribble, error) {
	m, err := object(value, "chunks", "duration")
	if err != nil {
		return nil, err
	}
	chunks, err := strconv.Atoi(fmt.Sprint(m["chunks"]))
	if err != nil || chunks < 2 || chunks > 64 {
		return nil, errors.New("chunks: expected 2 to 64")
	}
	raw, _ := m["duration"].(string)
	d, err := time.ParseDuration(raw)
	if err != nil || d%time.Millisecond != 0 || d.Milliseconds() < int64(chunks) || d > 30*time.Second {
		return nil, errors.New("duration: expected whole milliseconds, at least 1ms per chunk and at most 30s")
	}
	return &dribble{Chunks: chunks, Duration: d}, nil
}

func parseReply(value any, sc *stepport.Scenario) (reply, error) {
	var r reply
	if sc != nil {
		rendered, err := sc.Render(value)
		if err != nil {
			return r, err
		}
		value = rendered
	}
	m, err := object(value, "status", "headers", "cookies", "delay", "dribble", "fault", "json", "bodyText", "bodyFile")
	if err != nil {
		return r, err
	}
	if raw, ok := m["delay"]; ok {
		delay, _ := raw.(string)
		r.Delay, err = time.ParseDuration(delay)
		if err != nil || r.Delay < 0 || r.Delay%time.Millisecond != 0 || r.Delay.Milliseconds() > math.MaxInt32 {
			return r, errors.New("delay: expected a nonnegative duration in whole milliseconds")
		}
	}
	if raw, ok := m["fault"]; ok {
		r.Fault, _ = raw.(string)
		if r.Fault != "connectionReset" && r.Fault != "emptyResponse" {
			return r, errors.New("fault: expected connectionReset or emptyResponse")
		}
		for k := range m {
			if k != "fault" && k != "delay" {
				return r, errors.New("fault: only delay may accompany a fault")
			}
		}
		return r, nil
	}
	// A scalar environment override may supply status as decimal text.
	code := fmt.Sprint(m["status"])
	r.Status, err = strconv.Atoi(code)
	if err != nil || len(code) != 3 || r.Status < 100 || r.Status > 599 {
		return r, errors.New("status: expected an HTTP status from 100 to 599")
	}
	if raw, ok := m["dribble"]; ok {
		_, hasJSON := m["json"]
		if m["delay"] != nil || r.Status < 200 || r.Status == 204 || r.Status == 205 || r.Status == 304 ||
			(!hasJSON && m["bodyFile"] == nil && m["bodyText"] == nil) {
			return r, errors.New("dribble: expected a response with a body and no fixed delay")
		}
		r.Dribble, err = parseDribble(raw)
		if err != nil {
			return r, fmt.Errorf("dribble.%w", err)
		}
	}
	headers, err := fields(m, "headers")
	if err != nil {
		return r, err
	}
	cookies, err := fields(m, "cookies")
	if err != nil {
		return r, err
	}
	r.Headers = make(http.Header)
	for name, v := range headers {
		if !httpconfig.HeaderName(name) {
			return r, errors.New("headers: transport-managed response header")
		}
		r.Headers.Set(name, v)
	}
	for _, name := range slices.Sorted(maps.Keys(cookies)) {
		cookie := http.Cookie{Name: name, Value: cookies[name]}
		r.Headers.Add("Set-Cookie", cookie.String())
	}
	var body stepport.Resource
	for _, key := range []string{"json", "bodyText", "bodyFile"} {
		v, ok := m[key]
		if !ok {
			continue
		}
		if body.Format != "" {
			return r, errors.New("expected only one of json, bodyText and bodyFile")
		}
		switch key {
		case "json":
			body = stepport.Resource{Format: "json", Value: v}
		case "bodyText":
			if _, ok := v.(string); !ok {
				return r, errors.New("bodyText: expected a string")
			}
			body = stepport.Resource{Format: "text", Value: v}
		case "bodyFile":
			path, _ := v.(string)
			if path == "" {
				return r, errors.New("bodyFile: expected a fixture path")
			}
			if sc == nil {
				return r, nil
			}
			body, err = sc.Load(path)
			if err != nil {
				return r, fmt.Errorf("bodyFile: %w", err)
			}
		}
	}
	if sc != nil && body.Format != "" {
		data, media, err := httpconfig.EncodeBody(body.Format, body.Value)
		if err != nil {
			return r, err
		}
		if r.Dribble != nil && len(data) < r.Dribble.Chunks {
			return r, errors.New("dribble: expected at least one body byte per chunk")
		}
		text := string(data)
		r.Body = &text
		if r.Headers.Get("Content-Type") == "" {
			r.Headers.Set("Content-Type", media)
		}
	}
	return r, nil
}
