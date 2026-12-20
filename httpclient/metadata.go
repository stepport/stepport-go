package httpclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

func registerMetadata(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpclient.saveHeader", Pattern: "I save the HTTP response header {string} as {string}",
		Usage:   "Save the only value of a selected response header without changing request defaults.",
		Example: `I save the HTTP response header "ETag" as "validator"`,
	}, saveHeader)
	r.Step(stepport.Step{
		ID: "httpclient.headerCount", Pattern: "the HTTP response header {string} value count should be {int}",
		Usage:   "Count header values as received, including empty values. Zero requires absence.",
		Example: `the HTTP response header "ETag" value count should be 1`,
	}, headerCount)
	r.Step(stepport.Step{
		ID: "httpclient.headerAt", Pattern: "the HTTP response header {string} value {int} should equal {string}",
		Usage:   "Check one value of a response header by its one-based index.",
		Example: `the HTTP response header "Vary" value 1 should equal "Accept"`,
	}, headerAt)
	r.Step(stepport.Step{
		ID: "httpclient.headerDifferent", Pattern: "the HTTP response header {string} should differ from {string}",
		Usage:   "Require exactly one value and compare it with a previous value or literal.",
		Example: `the HTTP response header "ETag" should differ from "${validator}"`,
	}, headerDifferent)
	r.Step(stepport.Step{
		ID: "httpclient.cookieAttribute", Pattern: "the HTTP response cookie {string} attribute {string} should equal {string}",
		Usage:   "Compare a Set-Cookie attribute on the only cookie with the given name.",
		Example: `the HTTP response cookie "locale" attribute "Secure" should equal "true"`,
	}, cookieAttribute)
}

func selectedHeader(ctx context.Context, args stepport.Arguments) ([]string, error) {
	if args.Table != nil || args.DocString != nil {
		return nil, errors.New("unexpected argument for HTTP response metadata")
	}
	last := ctx.Value(stateKey{}).(*state).last
	if last.status == 0 {
		return nil, diagnostic.Mark(diagnostic.Selection, errors.New("no HTTP response in this scenario"))
	}
	if !httpconfig.Token(args.Values[0]) {
		return nil, errors.New("invalid HTTP response header name")
	}
	return last.header.Values(args.Values[0]), nil
}

func oneHeader(ctx context.Context, args stepport.Arguments) (string, error) {
	fields, err := selectedHeader(ctx, args)
	if err != nil {
		return "", err
	}
	if len(fields) != 1 {
		return "", fmt.Errorf("expected one HTTP response header value, got %d", len(fields))
	}
	return fields[0], nil
}

func saveHeader(ctx context.Context, args stepport.Arguments) error {
	value, err := oneHeader(ctx, args)
	if err != nil {
		return err
	}
	sc, _ := stepport.FromContext(ctx)
	return sc.Set(args.Values[1], value)
}

func headerCount(ctx context.Context, args stepport.Arguments) error {
	fields, err := selectedHeader(ctx, args)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(args.Values[1])
	if err != nil || n < 0 {
		return errors.New("expected a nonnegative HTTP header value count")
	}
	if n != len(fields) {
		return diagnostic.Compare(fmt.Errorf("expected %d HTTP response header values, got %d", n, len(fields)), "values", "exactly", int64(n), int64(len(fields)))
	}
	return nil
}

func headerAt(ctx context.Context, args stepport.Arguments) error {
	fields, err := selectedHeader(ctx, args)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(args.Values[1])
	if err != nil || n < 1 || n > len(fields) {
		return fmt.Errorf("invalid HTTP header index for %d values", len(fields))
	}
	args.Values = []string{args.Values[0], args.Values[2]}
	return checkHeaderValue(ctx, args, "header", fields[n-1:n])
}

func headerDifferent(ctx context.Context, args stepport.Arguments) error {
	got, err := oneHeader(ctx, args)
	if err != nil {
		return err
	}
	sc, _ := stepport.FromContext(ctx)
	want, err := sc.Interpolate(args.Values[1])
	if err != nil {
		return err
	}
	if got == want {
		return errors.New("HTTP response header did not change")
	}
	return nil
}

func cookieAttribute(ctx context.Context, args stepport.Arguments) error {
	last := ctx.Value(stateKey{}).(*state).last
	if last.status == 0 {
		return diagnostic.Mark(diagnostic.Selection, errors.New("no HTTP response in this scenario"))
	}
	if args.DocString != nil || args.Table != nil || !httpconfig.Token(args.Values[0]) {
		return errors.New("expected a cookie name without extra arguments")
	}
	value, err := attribute(last.header.Values("Set-Cookie"), args.Values[0], args.Values[1])
	if err != nil {
		return err
	}
	sc, _ := stepport.FromContext(ctx)
	want, err := sc.Interpolate(args.Values[2])
	if err != nil {
		return err
	}
	if value != want {
		return errors.New("HTTP response cookie attribute mismatch")
	}
	return nil
}

// Parse each field separately. Combining them at commas breaks Expires.
// Never choose a cookie by order when path or domain variants share a name.
func attribute(fields []string, name, key string) (string, error) {
	var cookie *http.Cookie
	var raw string
	for _, line := range fields {
		c, err := http.ParseSetCookie(line)
		if err != nil {
			return "", errors.New("malformed Set-Cookie field")
		}
		if c.Name != name {
			continue
		}
		if cookie != nil {
			return "", errors.New("ambiguous HTTP response cookie name")
		}
		cookie, raw = c, line
	}
	if cookie == nil {
		return "", errors.New("missing HTTP response cookie")
	}
	key = strings.ToLower(key)
	present := false
	for _, attr := range strings.Split(raw, ";")[1:] {
		field, _, assigned := strings.Cut(strings.TrimSpace(attr), "=")
		if !strings.EqualFold(field, key) {
			continue
		}
		if present || (key == "secure" || key == "httponly") == assigned {
			return "", errors.New("duplicate or malformed cookie attribute")
		}
		present = true
	}
	for _, raw := range cookie.Unparsed {
		field, _, _ := strings.Cut(raw, "=")
		if strings.EqualFold(field, key) {
			return "", errors.New("malformed cookie attribute")
		}
	}
	switch key {
	case "secure":
		return strconv.FormatBool(cookie.Secure), nil
	case "httponly":
		return strconv.FormatBool(cookie.HttpOnly), nil
	case "samesite":
		switch cookie.SameSite {
		case http.SameSiteStrictMode:
			return "Strict", nil
		case http.SameSiteLaxMode:
			return "Lax", nil
		case http.SameSiteNoneMode:
			return "None", nil
		}
	case "path":
		if present {
			return cookie.Path, nil
		}
	case "domain":
		if present {
			return cookie.Domain, nil
		}
	case "expires":
		if !cookie.Expires.IsZero() {
			return cookie.Expires.UTC().Format(time.RFC3339), nil
		}
	default:
		return "", errors.New("unsupported HTTP response cookie attribute")
	}
	return "", errors.New("missing or invalid HTTP response cookie attribute")
}
