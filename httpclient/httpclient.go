// Package httpclient provides StepPort steps for JSON requests to named endpoints.
package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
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

type endpoint struct{ Method, Path string }

type config struct {
	BaseURL   string `yaml:"baseURL"`
	Timeout   time.Duration
	Headers   map[string]string
	Endpoints map[string]endpoint
}

type client struct {
	cfg  config
	root string
	http *http.Client
}

type responseKey struct{}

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
	c := client{cfg: cfg, root: r.Fixtures(), http: &http.Client{
		Timeout:       cfg.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	r.Before(func(ctx context.Context) (context.Context, error) {
		return context.WithValue(ctx, responseKey{}, &response{}), nil
	})
	r.Step(stepport.Step{
		ID: "httpclient.sendFile", Pattern: "I send an HTTP request to {string} using {string}",
		Usage: "Send a JSON fixture to a named endpoint.", Example: `I send an HTTP request to "create-payment" using "requests/payment.json"`,
	}, c.send)
	r.Step(stepport.Step{
		ID: "httpclient.status", Pattern: "the HTTP response status should be {int}",
		Usage: "Check the latest HTTP status.", Example: "the HTTP response status should be 201",
	}, status)
	r.Step(stepport.Step{
		ID: "httpclient.body", Pattern: "the HTTP response body should match {string}",
		Usage: "Compare the latest JSON response with a fixture.", Example: `the HTTP response body should match "responses/payment-created.json"`,
	}, c.match)
	r.Step(stepport.Step{
		ID: "httpclient.save", Pattern: "I save the HTTP response field {string} as {string}",
		Usage: "Save a top-level JSON field in scenario state.", Example: `I save the HTTP response field "$.id" as "paymentId"`,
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
	last := ctx.Value(responseKey{}).(*response)
	*last = response{}
	name := args.Values[0]
	ep, ok := c.cfg.Endpoints[name]
	if !ok {
		return fmt.Errorf("unknown HTTP endpoint %q", name)
	}
	sc, _ := stepport.FromContext(ctx)
	path, err := fixture.String(sc, ep.Path)
	if err != nil {
		return fmt.Errorf("endpoints.%s.path: %w", name, err)
	}
	if !httpconfig.Path(path) {
		return fmt.Errorf("invalid resolved path for %q", name)
	}
	value, err := fixture.Load(sc, c.root, args.Values[1])
	if err != nil {
		return err
	}
	body, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("cannot encode JSON request to %q", name)
	}
	target := strings.TrimRight(c.cfg.BaseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, ep.Method, target, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("invalid request to %q", name)
	}
	req.Header.Set("Content-Type", "application/json")
	// Keep the order of UUID generation stable for seeded suites.
	for _, key := range slices.Sorted(maps.Keys(c.cfg.Headers)) {
		value, err := fixture.String(sc, c.cfg.Headers[key])
		if err != nil {
			return fmt.Errorf("header %q: %w", key, err)
		}
		req.Header.Set(key, value)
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
	*last = response{status: res.StatusCode, body: data}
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
	got := ctx.Value(responseKey{}).(*response).status
	if got == 0 {
		return errors.New("no HTTP response in this scenario")
	}
	if got != want {
		return fmt.Errorf("expected HTTP status %d, got %d", want, got)
	}
	return nil
}

func responseJSON(ctx context.Context) (any, error) {
	last := ctx.Value(responseKey{}).(*response)
	if last.status == 0 {
		return nil, errors.New("no HTTP response in this scenario")
	}
	value, err := fixture.Decode(last.body)
	if err != nil {
		return nil, fmt.Errorf("invalid HTTP response JSON: %w", err)
	}
	return value, nil
}

func (c client) match(ctx context.Context, args stepport.Arguments) error {
	actual, err := responseJSON(ctx)
	if err != nil {
		return err
	}
	sc, _ := stepport.FromContext(ctx)
	expected, err := fixture.Load(sc, c.root, args.Values[0])
	if err != nil {
		return err
	}
	return fixture.Match(expected, actual)
}

var field = regexp.MustCompile(`^\$\.[A-Za-z_][A-Za-z0-9_]*$`)

func save(ctx context.Context, args stepport.Arguments) error {
	path := args.Values[0]
	if !field.MatchString(path) {
		return fmt.Errorf("unsupported HTTP response selector %q, expected $.field", path)
	}
	value, err := responseJSON(ctx)
	if err != nil {
		return err
	}
	object, _ := value.(map[string]any)
	item, found := object[path[2:]]
	if !found {
		return fmt.Errorf("missing HTTP response field %s", path)
	}
	sc, _ := stepport.FromContext(ctx)
	return sc.Set(args.Values[1], item)
}
