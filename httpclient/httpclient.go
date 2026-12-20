// Package httpclient provides StepPort steps for HTTP requests and response checks.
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

// New creates an extension configured by the httpclient section of stepport.yaml.
func New() stepport.Extension { return extension{} }

type extension struct{}

func (extension) Name() string { return "httpclient" }

type endpoint struct {
	Method          string
	Path            string `stepport:"template"`
	FollowRedirects *bool  `yaml:"followRedirects"`
	Timeout         time.Duration
}

type config struct {
	BaseURL         string `yaml:"baseURL"`
	Timeout         time.Duration
	FollowRedirects bool              `yaml:"followRedirects"`
	Headers         map[string]string `stepport:"template"`
	Endpoints       map[string]endpoint
}

type client struct {
	fixtures string
	cfg      config
}

type stateKey struct{}

type state struct {
	concurrent []string
	pending    requestOptions
	history
	last     response
	attempt  *attempt
	streams  map[string]*responseStream
	download *download
}

type response struct {
	// Retain the effective request privately for relative report links and operation checks.
	method, address      string
	status               int
	body                 []byte
	header               http.Header
	headersAt, elapsed   time.Duration
	firstByte, firstBody *time.Duration
}

func (extension) Register(r *stepport.Registry) error {
	cfg := config{Timeout: 5 * time.Second}
	if err := r.Config(&cfg); err != nil {
		return err
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	c := client{cfg: cfg, fixtures: r.Fixtures()}
	r.Before(func(ctx context.Context) (context.Context, error) {
		return context.WithValue(ctx, stateKey{}, &state{}), nil
	})
	r.Step(stepport.Step{
		ID: "httpclient.headers", Pattern: "I set the HTTP request headers",
		Usage: "Set headers for the next request with a name and value table.", Example: "I set the HTTP request headers",
	}, setHeaders)
	r.Step(stepport.Step{
		ID: "httpclient.name", Pattern: "I name the next HTTP request {string}",
		Usage: "Assign a unique name to the next request.", Example: `I name the next HTTP request "health"`,
	}, nameRequest)
	r.Step(stepport.Step{
		ID: "httpclient.removeHeader", Pattern: "I remove the HTTP request header {string}",
		Usage: "Omit a default header on the next send.", Example: `I remove the HTTP request header "Authorization"`,
	}, removeHeader)
	r.Step(stepport.Step{
		ID: "httpclient.query", Pattern: "I set the HTTP request query parameters",
		Usage: "Supply one or more values per key on the next send.", Example: `I set the HTTP request query parameters`,
	}, setQuery)
	r.Step(stepport.Step{
		ID: "httpclient.cookies", Pattern: "I set the HTTP request cookies",
		Usage: "Supply a name and value table of request cookies.", Example: `I set the HTTP request cookies`,
	}, setCookies)
	r.Step(stepport.Step{
		ID: "httpclient.send", Pattern: "I send an HTTP request to {string}",
		Usage: "Send a request without a body to an endpoint or method and URL.", Example: `I send an HTTP request to "GET /health"`,
	}, c.sendEmpty)
	r.Step(stepport.Step{
		ID: "httpclient.select", Pattern: "I select the HTTP response for {string}",
		Usage: "Select a completed request by its scenario-local name.", Example: `I select the HTTP response for "health"`,
	}, selectResponse)
	r.Step(stepport.Step{
		ID: "httpclient.elapsed", Pattern: "the HTTP response time should be within {string}",
		Usage: "Check total time through reading the selected response.", Example: `the HTTP response time should be within "5s"`,
	}, checkElapsed)
	c.registerAttempts(r)
	c.registerStreams(r)
	c.registerDownloads(r)
	c.registerForms(r)
	registerMetadata(r)
	c.registerConcurrency(r)
	c.registerPages(r)
	c.registerReports(r)
	c.registerContract(r)
	registerMeasurements(r)
	r.Step(stepport.Step{
		ID: "httpclient.header", Pattern: "the HTTP response header {string} should equal {string}",
		Usage: "Compare a single response header value.", Example: `the HTTP response header "Location" should equal "/health"`,
	}, checkHeader)
	r.Step(stepport.Step{
		ID: "httpclient.cookie", Pattern: "the HTTP response cookie {string} should equal {string}",
		Usage: "Compare a single response cookie value.", Example: `the HTTP response cookie "locale" should equal "pt-BR"`,
	}, checkCookie)
	r.Step(stepport.Step{
		ID: "httpclient.empty", Pattern: "the HTTP response body should be empty",
		Usage: "Require a zero-byte response body.", Example: `the HTTP response body should be empty`,
	}, checkEmpty)
	r.Step(stepport.Step{
		ID: "httpclient.sendFile", Pattern: "I send an HTTP request to {string} using {string}",
		Usage: "Send a fixture to an endpoint or method and URL.", Example: `I send an HTTP request to "create-payment" using "requests/payment.json"`,
	}, c.send)
	r.Step(stepport.Step{
		ID: "httpclient.sendInline", Pattern: "I send an HTTP request to {string} with body",
		Usage: "Send a typed Doc String to an endpoint or method and URL.", Example: `I send an HTTP request to "create-payment" with body`,
	}, c.send)
	r.Step(stepport.Step{
		ID: "httpclient.status", Pattern: "the HTTP response status should be {int}",
		Usage: "Check the selected HTTP status.", Example: "the HTTP response status should be 201",
	}, status)
	r.Step(stepport.Step{
		ID: "httpclient.namedStatus", Pattern: "the HTTP response status for {string} should be {int}",
		Usage:   "Check a named response without changing the selected result or sending another request.",
		Example: `the HTTP response status for "submission" should be 202`,
	}, namedStatus)
	r.Step(stepport.Step{
		ID: "httpclient.body", Pattern: "the HTTP response body should match {string}",
		Usage: "Compare the selected structured or text response with a fixture.", Example: `the HTTP response body should match "responses/payment-created.json"`,
	}, match)
	r.Step(stepport.Step{
		ID: "httpclient.field", Pattern: "the HTTP response field {string} should equal {string}",
		Usage: "Compare one JSONPath or XPath result with a literal or placeholder.", Example: `the HTTP response field "$.status" should equal "DECLINED"`,
	}, equalField)
	r.Step(stepport.Step{
		ID: "httpclient.save", Pattern: "I save the HTTP response field {string} as {string}",
		Usage: "Save one JSONPath or XPath result in scenario state.", Example: `I save the HTTP response field "$.id" as "paymentId"`,
	}, save)
	return nil
}

func (cfg config) validate() error {
	if cfg.Timeout <= 0 {
		return errors.New("timeout must be positive")
	}
	if (cfg.BaseURL != "" || len(cfg.Endpoints) > 0) && !httpconfig.BaseURL(cfg.BaseURL) {
		return errors.New("baseURL must be an HTTP(S) URL without credentials, query or fragment")
	}
	seen := make(map[string]bool)
	for key := range cfg.Headers {
		if !httpconfig.HeaderName(key) {
			return errors.New("invalid or transport-managed HTTP header name")
		}
		name := http.CanonicalHeaderKey(key)
		if seen[name] {
			return fmt.Errorf("duplicate HTTP header %q", name)
		}
		seen[name] = true
	}
	for name, ep := range cfg.Endpoints {
		if ep.Timeout < 0 {
			return fmt.Errorf("endpoints.%s.timeout must not be negative", name)
		}
		if !httpconfig.Path(ep.Path) {
			return fmt.Errorf("endpoints.%s.path must start with a single / and contain no query or fragment", name)
		}
		if _, err := http.NewRequest(ep.Method, cfg.BaseURL+ep.Path, nil); ep.Method == "" || err != nil {
			return fmt.Errorf("endpoints.%s: invalid HTTP method or path", name)
		}
	}
	return nil
}

// Raw transport errors can contain resolved URLs or credentials.
func transportError(name, operation string, err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return diagnostic.Mark(diagnostic.Transport, fmt.Errorf("%s for %q timed out: %w", operation, name, context.DeadlineExceeded))
	case errors.Is(err, context.Canceled):
		return context.Canceled
	default:
		return diagnostic.Mark(diagnostic.Transport, fmt.Errorf("%s for %q failed", operation, name))
	}
}

func status(ctx context.Context, args stepport.Arguments) error {
	return compareStatus(ctx.Value(stateKey{}).(*state).last.status, args.Values[0])
}

func namedStatus(ctx context.Context, args stepport.Arguments) error {
	s := ctx.Value(stateKey{}).(*state)
	if args.DocString != nil || args.Table != nil {
		return errors.New("unexpected argument for named HTTP status")
	}
	result, ok := s.named[args.Values[0]]
	if !ok {
		return diagnostic.Mark(diagnostic.Selection, errors.New("name and complete an HTTP request before checking its status"))
	}
	return compareStatus(result.status, args.Values[1])
}

func compareStatus(got int, raw string) error {
	want, err := strconv.Atoi(raw)
	if err != nil || want < 100 || want > 599 {
		return errors.New("expected an HTTP status between 100 and 599")
	}
	if got == 0 {
		return diagnostic.Mark(diagnostic.Selection, errors.New("no HTTP response in this scenario"))
	}
	if got != want {
		return diagnostic.Compare(fmt.Errorf("expected HTTP status %d, got %d", want, got), "status", "exactly", int64(want), int64(got))
	}
	return nil
}

func responseBody(ctx context.Context) ([]byte, error) {
	last := ctx.Value(stateKey{}).(*state).last
	if last.status == 0 {
		return nil, diagnostic.Mark(diagnostic.Selection, errors.New("no HTTP response in this scenario"))
	}
	return last.body, nil
}

func responseField(ctx context.Context, path string) (any, error) {
	var values []any
	switch {
	case strings.HasPrefix(path, "$"):
		value, err := structuredResponse(ctx)
		if err != nil {
			return nil, err
		}
		values, err = stepport.JSONPath(value, path)
		if err != nil {
			return nil, fmt.Errorf("unsupported HTTP response selector: %w", err)
		}
	case strings.HasPrefix(path, "/"):
		body, err := responseBody(ctx)
		if err != nil {
			return nil, err
		}
		values, err = stepport.XPath(string(body), path, nil)
		if err != nil {
			return nil, fmt.Errorf("HTTP response XPath: %w", err)
		}
	default:
		return nil, errors.New("unsupported HTTP response selector, expected JSONPath ($) or XPath (/)")
	}
	switch len(values) {
	case 0:
		return nil, fmt.Errorf("missing HTTP response field %s", path)
	case 1:
		return values[0], nil
	default:
		return nil, fmt.Errorf("HTTP response field %s: expected one match, got %d", path, len(values))
	}
}

func equalField(ctx context.Context, args stepport.Arguments) error {
	path := args.Values[0]
	actual, err := responseField(ctx, path)
	if err != nil {
		return err
	}
	sc, _ := stepport.FromContext(ctx)
	expected, err := sc.Render(args.Values[1])
	if err != nil {
		return err
	}
	// A selector can discard the sensitive parent key of a numeric value.
	if err := sc.Match(expected, actual, stepport.MatchOptions{Literal: true}); err != nil {
		return fmt.Errorf("HTTP response field %s: value mismatch", path)
	}
	return nil
}

func save(ctx context.Context, args stepport.Arguments) error {
	item, err := responseField(ctx, args.Values[0])
	if err != nil {
		return err
	}
	sc, _ := stepport.FromContext(ctx)
	return sc.Set(args.Values[1], item)
}

func checkEmpty(ctx context.Context, _ stepport.Arguments) error {
	body, err := responseBody(ctx)
	if err != nil {
		return err
	}
	if len(body) != 0 {
		return fmt.Errorf("expected an empty HTTP response body, size in bytes was %d", len(body))
	}
	return nil
}

func checkHeader(ctx context.Context, args stepport.Arguments) error {
	last := ctx.Value(stateKey{}).(*state).last
	if !httpconfig.Token(args.Values[0]) {
		return errors.New("invalid HTTP response header name")
	}
	return checkValue(ctx, args, "header", last.header.Values(args.Values[0]))
}

func checkCookie(ctx context.Context, args stepport.Arguments) error {
	last := ctx.Value(stateKey{}).(*state).last
	res := &http.Response{Header: last.header}
	var values []string
	for _, cookie := range res.Cookies() {
		if cookie.Name == args.Values[0] {
			values = append(values, cookie.Value)
		}
	}
	return checkValue(ctx, args, "cookie", values)
}

func checkValue(ctx context.Context, args stepport.Arguments, kind string, values []string) error {
	if ctx.Value(stateKey{}).(*state).last.status == 0 {
		return diagnostic.Mark(diagnostic.Selection, errors.New("no HTTP response in this scenario"))
	}
	return checkHeaderValue(ctx, args, kind, values)
}

func checkHeaderValue(ctx context.Context, args stepport.Arguments, kind string, values []string) error {
	if len(values) != 1 {
		return fmt.Errorf("HTTP response %s %q: expected one value, got %d", kind, args.Values[0], len(values))
	}
	sc, _ := stepport.FromContext(ctx)
	want, err := sc.Interpolate(args.Values[1])
	if err != nil {
		return err
	}
	if values[0] != want {
		return fmt.Errorf("HTTP response %s %q: value mismatch", kind, args.Values[0])
	}
	return nil
}
