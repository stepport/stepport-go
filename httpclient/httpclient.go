// Package httpclient provides StepPort steps for requests to named endpoints.
package httpclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

// New creates an extension configured by the httpclient section of stepport.yaml.
func New() stepport.Extension { return extension{} }

type extension struct{}

func (extension) Name() string { return "httpclient" }

type endpoint struct {
	Method string
	Path   string `stepport:"template"`
}

type config struct {
	BaseURL   string `yaml:"baseURL"`
	Timeout   time.Duration
	Headers   map[string]string `stepport:"template"`
	Endpoints map[string]endpoint
}

type client struct {
	cfg  config
	http *http.Client
}

type stateKey struct{}

type state struct {
	headers map[string]string
	last    response
}

type response struct {
	status int
	body   []byte
}

func (extension) Register(r *stepport.Registry) error {
	cfg := config{Timeout: 5 * time.Second}
	if err := r.Config(&cfg); err != nil {
		return err
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	c := client{cfg: cfg, http: &http.Client{
		Timeout:       cfg.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	r.Before(func(ctx context.Context) (context.Context, error) {
		return context.WithValue(ctx, stateKey{}, &state{}), nil
	})
	r.Step(stepport.Step{
		ID: "httpclient.headers", Pattern: "I set the HTTP request headers",
		Usage: "Set headers for the next request with a name and value table.", Example: "I set the HTTP request headers",
	}, setHeaders)
	r.Step(stepport.Step{
		ID: "httpclient.sendFile", Pattern: "I send an HTTP request to {string} using {string}",
		Usage: "Send a fixture to a named endpoint.", Example: `I send an HTTP request to "create-payment" using "requests/payment.json"`,
	}, c.send)
	r.Step(stepport.Step{
		ID: "httpclient.sendInline", Pattern: "I send an HTTP request to {string} with body",
		Usage: "Send a Doc String with a media type to a named endpoint.", Example: `I send an HTTP request to "create-payment" with body`,
	}, c.send)
	r.Step(stepport.Step{
		ID: "httpclient.status", Pattern: "the HTTP response status should be {int}",
		Usage: "Check the latest HTTP status.", Example: "the HTTP response status should be 201",
	}, status)
	r.Step(stepport.Step{
		ID: "httpclient.body", Pattern: "the HTTP response body should match {string}",
		Usage: "Compare the latest JSON response with a JSON or YAML fixture.", Example: `the HTTP response body should match "responses/payment-created.json"`,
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
		if !validHeader(key) {
			return errors.New("invalid or transport-managed HTTP header name")
		}
		name := http.CanonicalHeaderKey(key)
		if seen[name] {
			return fmt.Errorf("duplicate HTTP header %q", name)
		}
		seen[name] = true
	}
	for name, ep := range cfg.Endpoints {
		if !httpconfig.Path(ep.Path) {
			return fmt.Errorf("endpoints.%s.path must start with a single / and contain no query or fragment", name)
		}
		if _, err := http.NewRequest(ep.Method, cfg.BaseURL+ep.Path, nil); ep.Method == "" || err != nil {
			return fmt.Errorf("endpoints.%s: invalid HTTP method or path", name)
		}
	}
	return nil
}

const maxResponseBytes = 1 << 20

func (c client) send(ctx context.Context, args stepport.Arguments) error {
	s := ctx.Value(stateKey{}).(*state)
	headers := s.headers
	*s = state{}
	name := args.Values[0]
	ep, ok := c.cfg.Endpoints[name]
	if !ok {
		return fmt.Errorf("unknown HTTP endpoint %q", name)
	}
	sc, _ := stepport.FromContext(ctx)
	path, err := sc.Interpolate(ep.Path)
	if err != nil {
		return fmt.Errorf("endpoints.%s.path: %w", name, err)
	}
	if !httpconfig.Path(path) {
		return fmt.Errorf("invalid resolved path for %q", name)
	}
	body, mediaType, err := requestBody(sc, args)
	if err != nil {
		return err
	}
	target := strings.TrimRight(c.cfg.BaseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, ep.Method, target, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("invalid request to %q", name)
	}
	req.Header.Set("Content-Type", mediaType)
	if err := applyHeaders(sc, req.Header, c.cfg.Headers, headers); err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return transportError(name, "send request", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))
	if err != nil {
		return transportError(name, "read response", err)
	}
	if len(data) > maxResponseBytes {
		return fmt.Errorf("HTTP response from %q exceeds %d bytes", name, maxResponseBytes)
	}
	s.last = response{status: res.StatusCode, body: data}
	return nil
}

// Raw transport errors can contain resolved URLs or credentials.
func transportError(name, operation string, err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s for %q timed out: %w", operation, name, context.DeadlineExceeded)
	case errors.Is(err, context.Canceled):
		return context.Canceled
	default:
		return fmt.Errorf("%s for %q failed", operation, name)
	}
}

func status(ctx context.Context, args stepport.Arguments) error {
	want, err := strconv.Atoi(args.Values[0])
	if err != nil || want < 100 || want > 599 {
		return errors.New("expected an HTTP status between 100 and 599")
	}
	got := ctx.Value(stateKey{}).(*state).last.status
	if got == 0 {
		return errors.New("no HTTP response in this scenario")
	}
	if got != want {
		return fmt.Errorf("expected HTTP status %d, got %d", want, got)
	}
	return nil
}

func responseBody(ctx context.Context) ([]byte, error) {
	last := ctx.Value(stateKey{}).(*state).last
	if last.status == 0 {
		return nil, errors.New("no HTTP response in this scenario")
	}
	return last.body, nil
}

func responseJSON(ctx context.Context) (any, error) {
	body, err := responseBody(ctx)
	if err != nil {
		return nil, err
	}
	value, err := fixture.Decode(body)
	if err != nil {
		return nil, fmt.Errorf("invalid HTTP response JSON: %w", err)
	}
	return value, nil
}

func match(ctx context.Context, args stepport.Arguments) error {
	actual, err := responseJSON(ctx)
	if err != nil {
		return err
	}
	sc, _ := stepport.FromContext(ctx)
	return sc.MatchFixture(args.Values[0], actual)
}

func responseField(ctx context.Context, path string) (any, error) {
	var values []any
	switch {
	case strings.HasPrefix(path, "$"):
		value, err := responseJSON(ctx)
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
