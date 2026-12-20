// Package httpmock registers named HTTP mocks scoped to a StepPort scenario.
package httpmock

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

type extension struct{}

// New creates an extension configured by the httpmock section of stepport.yaml.
func New() stepport.Extension { return extension{} }

func (extension) Name() string { return "httpmock" }

type config struct {
	Providers map[string]struct{ Type, URL string }
	Mocks     map[string]fixture.YAMLValue `stepport:"template"`
}

type activeKey struct{}
type activeMocks map[string]activation

func (extension) Register(r *stepport.Registry) error {
	var cfg config
	if err := r.Config(&cfg); err != nil {
		return err
	}
	providers := make(map[string]provider)
	for _, name := range slices.Sorted(maps.Keys(cfg.Providers)) {
		p := cfg.Providers[name]
		if p.Type != "wiremock" {
			return fmt.Errorf("providers.%s.type: expected wiremock", name)
		}
		if !httpconfig.BaseURL(p.URL) {
			return fmt.Errorf("providers.%s.url: expected an HTTP(S) base URL without credentials, query or fragment", name)
		}
		providers[name] = wiremock(p.URL)
	}
	definitions := make(map[string]map[string]any)
	for _, name := range slices.Sorted(maps.Keys(cfg.Mocks)) {
		value := cfg.Mocks[name].Value
		_, err := parseDefinition(value, providers, nil)
		if err != nil {
			return fmt.Errorf("mocks.%s.%w", name, err)
		}
		definitions[name] = value.(map[string]any)
	}

	r.Before(func(ctx context.Context) (context.Context, error) {
		return context.WithValue(ctx, activeKey{}, make(activeMocks)), nil
	})
	mocks := catalogue{providers, definitions, r.Fixtures()}
	r.Step(stepport.Step{
		ID: "httpmock.enable", Pattern: "the HTTP mock {string} is enabled",
		Usage: "Enable a configured mock for this scenario.", Example: `the HTTP mock "get-customer" is enabled`,
	}, mocks.enable(configured))
	r.Step(stepport.Step{
		ID: "httpmock.enableInline", Pattern: "the HTTP mock {string} is enabled with response",
		Usage: "Supply a response Doc String for a configured request.", Example: `the HTTP mock "broken-bank" is enabled with response`,
	}, mocks.enable(inlineResponse))
	r.Step(stepport.Step{
		ID: "httpmock.define", Pattern: "the HTTP mock {string} is enabled with definition",
		Usage: "Enable a complete mock from a JSON or YAML Doc String.", Example: `the HTTP mock "probe" is enabled with definition`,
	}, mocks.enable(inlineDefinition))
	registerChecks(r)
	registerProviderChecks(r, providers)
	return nil
}

type catalogue struct {
	providers   map[string]provider
	definitions map[string]map[string]any
	fixtures    string
}

type source int

const (
	configured source = iota
	inlineResponse
	inlineDefinition
)

func (c catalogue) enable(src source) func(context.Context, stepport.Arguments) error {
	return func(ctx context.Context, args stepport.Arguments) error {
		name := args.Values[0]
		active := ctx.Value(activeKey{}).(activeMocks)
		if _, exists := active[name]; exists {
			return fmt.Errorf("HTTP mock %q already enabled", name)
		}
		sc, _ := stepport.FromContext(ctx)
		d, err := c.resolve(sc, src, args)
		if err != nil {
			return fmt.Errorf("mocks.%s: %w", name, err)
		}
		handle, err := d.provider.enable(ctx, d.route, d.replies)
		if err != nil {
			return fmt.Errorf("enable HTTP mock %q: %w", name, err)
		}
		active[name] = handle
		sc.Cleanup(func(ctx context.Context) error {
			if err := handle.remove(ctx); err != nil {
				return fmt.Errorf("remove HTTP mock %q: %w", name, err)
			}
			return nil
		})
		return nil
	}
}

func (c catalogue) resolve(sc *stepport.Scenario, src source, args stepport.Arguments) (definition, error) {
	name := args.Values[0]
	var d definition
	raw, ok := c.definitions[name]
	if src == inlineDefinition && ok {
		return d, errors.New("inline definition would shadow a configured mock")
	}
	if src != inlineDefinition && !ok {
		return d, diagnostic.Mark(diagnostic.Reference, fmt.Errorf("unknown HTTP mock %q", name))
	}

	var doc any
	if src == configured {
		if args.DocString != nil || args.Table != nil {
			return d, errors.New("unexpected argument for a configured mock")
		}
	} else {
		if args.DocString == nil || args.Table != nil {
			return d, errors.New("expected a JSON or YAML Doc String")
		}
		var err error
		doc, err = fixture.Document(args.DocString.MediaType, []byte(args.DocString.Content))
		if err != nil {
			return d, fmt.Errorf("parse Doc String: %w", err)
		}
	}
	if src == inlineDefinition {
		return parseDefinition(doc, c.providers, sc)
	}

	if path, ok := raw["file"].(string); ok {
		value, err := fixture.Structured(c.fixtures, path)
		if err != nil {
			return d, err
		}
		raw, ok = value.(map[string]any)
		if !ok {
			return d, errors.New("expected a mock definition object")
		}
	}
	if src == inlineResponse {
		_, single := raw["response"]
		_, multiple := raw["responses"]
		if single || multiple {
			return d, errors.New("inline response requires a request without a configured response")
		}
		raw = maps.Clone(raw)
		raw["response"] = doc
	}
	return parseDefinition(raw, c.providers, sc)
}
