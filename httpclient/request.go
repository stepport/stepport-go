package httpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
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

func setHeaders(ctx context.Context, args stepport.Arguments) error {
	if args.Table == nil || args.DocString != nil || len(args.Table.Rows) < 2 || args.Table.Rows[0] == nil {
		return errors.New("expected a Data Table with name, value columns and at least one header")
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
	s := ctx.Value(stateKey{}).(*state)
	if s.headers == nil {
		s.headers = make(map[string]string)
	}
	for i, item := range table.Value.([]any) {
		row := item.(map[string]any)
		key, _ := row["name"].(string)
		if !validHeader(key) {
			return fmt.Errorf("row %d: invalid or transport-managed HTTP header name", i+2)
		}
		key = http.CanonicalHeaderKey(key)
		if _, ok := s.headers[key]; ok {
			return fmt.Errorf("row %d: duplicate HTTP header", i+2)
		}
		switch row["value"].(type) {
		case nil, map[string]any, []any:
			return fmt.Errorf("row %d: expected a non-null scalar header value", i+2)
		}
		value := fmt.Sprint(row["value"])
		if headerControl.MatchString(value) {
			return fmt.Errorf("row %d: invalid HTTP header value", i+2)
		}
		s.headers[key] = value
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
		if headerControl.MatchString(value) {
			return errors.New("invalid HTTP header value")
		}
		dst.Set(key, value)
	}
	for key, value := range overrides {
		dst.Set(key, value)
	}
	return nil
}
