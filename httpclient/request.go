package httpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/stepport/stepport-go"
)

func requestBody(sc *stepport.Scenario, args stepport.Arguments) ([]byte, string, error) {
	var body stepport.Resource
	var err error
	if len(args.Values) == 2 {
		if args.Table != nil || args.DocString != nil {
			return nil, "", errors.New("unexpected argument for a file request")
		}
		body, err = sc.Load(args.Values[1])
	} else {
		if args.DocString == nil || args.Table != nil || strings.TrimSpace(args.DocString.MediaType) == "" {
			return nil, "", errors.New("expected a Doc String with a media type")
		}
		body, err = sc.Inline(args)
	}
	if err != nil {
		return nil, "", err
	}

	switch body.Format {
	case "json", "yaml":
		// YAML is an alternative source for a structured JSON request.
		data, err := json.Marshal(body.Value)
		if err != nil {
			return nil, "", errors.New("cannot encode JSON request")
		}
		return data, "application/json", nil
	case "xml":
		return []byte(body.Value.(string)), "application/xml", nil
	case "text":
		return []byte(body.Value.(string)), "text/plain; charset=utf-8", nil
	default:
		return nil, "", errors.New("unsupported HTTP request body format")
	}
}

// RFC 9110 field names are tokens. Values may contain tabs, but no other controls.
var (
	headerName    = regexp.MustCompile(`^[!#$%&'*+\-.^_\x60|~0-9A-Za-z]+$`)
	headerControl = regexp.MustCompile(`[\x00-\x08\x0a-\x1f\x7f]`)
)

func validHeader(name string) bool {
	switch http.CanonicalHeaderKey(name) {
	case "Host", "Content-Length", "Transfer-Encoding", "Trailer":
		// net/http handles these outside Request.Header.
		return false
	}
	return headerName.MatchString(name)
}

func validHeaderValue(value string) bool {
	// Leading or trailing space and tab bytes are stripped by net/http.
	return !headerControl.MatchString(value) && strings.Trim(value, " \t") == value
}

// A new set of options is collected for each send. Header overrides include
// removals so that even an invalid placeholder in a skipped default is inert.
type requestOptions struct {
	headers map[string]string
	removed []string
	cookies map[string]bool
	query   url.Values
}

func setHeaders(ctx context.Context, args stepport.Arguments) error {
	return optionRows(ctx, args, ctx.Value(stateKey{}).(*state).pending.header)
}

func setQuery(ctx context.Context, args stepport.Arguments) error {
	return optionRows(ctx, args, ctx.Value(stateKey{}).(*state).pending.parameter)
}

func setCookies(ctx context.Context, args stepport.Arguments) error {
	return optionRows(ctx, args, ctx.Value(stateKey{}).(*state).pending.cookie)
}

func optionRows(ctx context.Context, args stepport.Arguments, add func(string, string) error) error {
	if args.Table == nil || args.DocString != nil || len(args.Table.Rows) < 2 || args.Table.Rows[0] == nil {
		return errors.New("expected a Data Table with name, value columns and at least one data row")
	}
	columns := args.Table.Rows[0].Cells
	if len(columns) != 2 || columns[0] == nil || columns[1] == nil ||
		columns[0].Value != "name" || columns[1].Value != "value" {
		return errors.New("expected Data Table columns name, value in that order")
	}
	sc, _ := stepport.FromContext(ctx)
	table, err := sc.Inline(args)
	if err != nil {
		return err
	}
	for i, item := range table.Value.([]any) {
		row := item.(map[string]any)
		name, ok := row["name"].(string)
		if !ok || strings.TrimSpace(name) == "" {
			return fmt.Errorf("row %d: expected a nonblank string name", i+2)
		}
		switch row["value"].(type) {
		case nil, map[string]any, []any:
			return fmt.Errorf("row %d: expected a non-null scalar value", i+2)
		}
		if err := add(name, fmt.Sprint(row["value"])); err != nil {
			return fmt.Errorf("row %d: %w", i+2, err)
		}
	}
	return nil
}

func (o *requestOptions) header(name, value string) error {
	if !validHeader(name) {
		return errors.New("invalid or transport-managed HTTP header name")
	}
	name = http.CanonicalHeaderKey(name)
	if _, exists := o.headers[name]; exists {
		return errors.New("duplicate HTTP header")
	}
	if !validHeaderValue(value) {
		return errors.New("invalid HTTP header value")
	}
	if o.headers == nil {
		o.headers = make(map[string]string)
	}
	o.headers[name] = value
	return nil
}

func removeHeader(ctx context.Context, args stepport.Arguments) error {
	if args.Table != nil || args.DocString != nil {
		return errors.New("unexpected argument for header removal")
	}
	o := &ctx.Value(stateKey{}).(*state).pending
	if err := o.header(args.Values[0], ""); err != nil {
		return err
	}
	o.removed = append(o.removed, http.CanonicalHeaderKey(args.Values[0]))
	return nil
}

func (o *requestOptions) parameter(name, value string) error {
	if strings.ContainsAny(name, "\r\n\x00") {
		return errors.New("invalid query parameter name")
	}
	if o.query == nil {
		o.query = make(url.Values)
	}
	o.query.Add(name, value)
	return nil
}

func (o *requestOptions) cookie(name, value string) error {
	cookie := http.Cookie{Name: name, Value: value}
	// net/http would silently drop invalid bytes and quote spaces and commas.
	if cookie.Valid() != nil || strings.ContainsAny(value, " ,") {
		return errors.New("invalid cookie name or value")
	}
	if o.cookies[name] {
		return errors.New("duplicate cookie")
	}
	if o.cookies == nil {
		if err := o.header("Cookie", cookie.String()); err != nil {
			return err
		}
		o.cookies = make(map[string]bool)
	} else {
		o.headers["Cookie"] += "; " + cookie.String()
	}
	o.cookies[name] = true
	return nil
}

func (o requestOptions) apply(sc *stepport.Scenario, req *http.Request, defaults map[string]string) error {
	// URL.Query drops malformed pairs, which could hide an invalid target.
	query, err := url.ParseQuery(req.URL.RawQuery)
	if err != nil {
		return errors.New("invalid query string in request URL")
	}
	if err := applyHeaders(sc, req.Header, defaults, o.headers); err != nil {
		return err
	}
	for _, name := range o.removed {
		req.Header.Del(name)
		if name == "User-Agent" {
			// A missing key makes net/http insert its own User-Agent.
			req.Header[name] = nil
		}
	}
	if len(o.query) != 0 {
		maps.Copy(query, o.query)
		req.URL.RawQuery = query.Encode()
	}
	return nil
}

func applyHeaders(sc *stepport.Scenario, dst http.Header, defaults, overrides map[string]string) error {
	// Only evaluate defaults in use. Stable ordering makes seeded UUIDs reproducible.
	for _, key := range slices.Sorted(maps.Keys(defaults)) {
		if _, ok := overrides[http.CanonicalHeaderKey(key)]; ok {
			continue
		}
		value, err := sc.Interpolate(defaults[key])
		if err != nil {
			return fmt.Errorf("header %q: %w", key, err)
		}
		if !validHeaderValue(value) {
			return errors.New("invalid HTTP header value")
		}
		dst.Set(key, value)
	}
	for key, value := range overrides {
		dst.Set(key, value)
	}
	return nil
}
