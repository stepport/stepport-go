// Package httpmock registers named HTTP mocks scoped to a StepPort scenario.
package httpmock

import (
	"context"
	"fmt"
	"net/http"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

type extension struct{}

// New creates an extension configured by the httpmock section of stepport.yaml.
func New() stepport.Extension { return extension{} }

func (extension) Name() string { return "httpmock" }

type config struct {
	Providers map[string]struct{ Type, URL string }
	Mocks     map[string]mock
}

type mock struct {
	Provider string
	Request  struct {
		Method string
		Path   string `stepport:"template"`
	}
	Response struct {
		Status int
		JSON   fixture.YAMLValue `stepport:"template"`
	}
}

type activeKey struct{}
type activeMocks map[string]wireStub

func (extension) Register(r *stepport.Registry) error {
	var cfg config
	if err := r.Config(&cfg); err != nil {
		return err
	}
	for name, provider := range cfg.Providers {
		if provider.Type != "wiremock" {
			return fmt.Errorf("providers.%s.type: expected wiremock", name)
		}
		if !httpconfig.BaseURL(provider.URL) {
			return fmt.Errorf("providers.%s.url: expected an HTTP(S) base URL without credentials, query or fragment", name)
		}
	}
	for name, m := range cfg.Mocks {
		if _, ok := cfg.Providers[m.Provider]; !ok {
			return fmt.Errorf("mocks.%s.provider: unknown provider %q", name, m.Provider)
		}
		if _, err := http.NewRequest(m.Request.Method, "http://example.test", nil); m.Request.Method == "" || err != nil {
			return fmt.Errorf("mocks.%s.request.method: expected an HTTP method", name)
		}
		if !httpconfig.Path(m.Request.Path) {
			return fmt.Errorf("mocks.%s.request.path: expected an absolute path without query or fragment", name)
		}
		if m.Response.Status < 100 || m.Response.Status > 599 {
			return fmt.Errorf("mocks.%s.response.status: expected an HTTP status from 100 to 599", name)
		}
	}

	r.Before(func(ctx context.Context) (context.Context, error) {
		return context.WithValue(ctx, activeKey{}, make(activeMocks)), nil
	})
	r.Step(stepport.Step{
		ID: "httpmock.enable", Pattern: "the HTTP mock {string} is enabled",
		Usage: "Enable a named mock for this scenario.", Example: `the HTTP mock "get-customer" is enabled`,
	}, cfg.enable)
	r.Step(stepport.Step{
		ID: "httpmock.once", Pattern: "the HTTP mock {string} should have been called once",
		Usage: "Check that the active mock served exactly one request.", Example: `the HTTP mock "authorize-payment" should have been called once`,
	}, once)
	return nil
}

func (c config) enable(ctx context.Context, args stepport.Arguments) error {
	name := args.Values[0]
	m, ok := c.Mocks[name]
	if !ok {
		return fmt.Errorf("unknown HTTP mock %q", name)
	}
	active := ctx.Value(activeKey{}).(activeMocks)
	if _, exists := active[name]; exists {
		return fmt.Errorf("HTTP mock %q already enabled", name)
	}
	sc, _ := stepport.FromContext(ctx)
	path, err := sc.Interpolate(m.Request.Path)
	if err != nil {
		return fmt.Errorf("mocks.%s.request.path: %w", name, err)
	}
	if !httpconfig.Path(path) {
		return fmt.Errorf("mocks.%s.request.path: invalid resolved path", name)
	}
	body, err := sc.Render(m.Response.JSON.Value)
	if err != nil {
		return fmt.Errorf("mocks.%s.response.json: %w", name, err)
	}

	stub := newWireStub(c.Providers[m.Provider].URL)
	if err := stub.create(ctx, m.Request.Method, path, m.Response.Status, body); err != nil {
		return fmt.Errorf("enable HTTP mock %q: %w", name, err)
	}
	active[name] = stub
	sc.Cleanup(func(ctx context.Context) error {
		if err := stub.remove(ctx); err != nil {
			return fmt.Errorf("remove HTTP mock %q: %w", name, err)
		}
		return nil
	})
	return nil
}

func once(ctx context.Context, args stepport.Arguments) error {
	name := args.Values[0]
	stub, ok := ctx.Value(activeKey{}).(activeMocks)[name]
	if !ok {
		return fmt.Errorf("HTTP mock %q is not enabled", name)
	}
	calls, err := stub.calls(ctx)
	if err != nil {
		return fmt.Errorf("inspect HTTP mock %q: %w", name, err)
	}
	if len(calls) != 1 {
		return fmt.Errorf("HTTP mock %q: expected 1 call, got %d", name, len(calls))
	}
	return nil
}
