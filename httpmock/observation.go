package httpmock

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
)

// A snapshot associates each event ID with its mapping ID, or the empty
// string for an unmatched request. It grants no authority to delete events.
type snapshot map[string]string

type observation struct {
	baseline snapshot
	previous snapshot
}

type observationsKey struct{}
type observations map[string]*observation

type providerCheck int

const (
	observeProvider providerCheck = iota
	silentProvider
	matchedProvider
	onlyMock
)

func registerProviderChecks(r *stepport.Registry, providers map[string]provider) {
	r.Before(func(ctx context.Context) (context.Context, error) {
		return context.WithValue(ctx, observationsKey{}, make(observations)), nil
	})
	r.Step(stepport.Step{
		ID: "httpmock.observe", Pattern: "I start observing HTTP provider {string}",
		Usage: "Take a baseline of all requests on a dedicated provider.", Example: `I start observing HTTP provider "bank"`,
	}, observeProvider.step(providers))
	r.Step(stepport.Step{
		ID: "httpmock.silent", Pattern: "the HTTP provider {string} should have received no requests",
		Usage: "Require no new requests since observation started.", Example: `the HTTP provider "bank" should have received no requests`,
	}, silentProvider.step(providers))
	r.Step(stepport.Step{
		ID: "httpmock.matched", Pattern: "the HTTP provider {string} should have no unmatched requests",
		Usage: "Require every new request to match a mapping.", Example: `the HTTP provider "bank" should have no unmatched requests`,
	}, matchedProvider.step(providers))
	r.Step(stepport.Step{
		ID: "httpmock.only", Pattern: "the HTTP provider {string} should have served only HTTP mock {string}",
		Usage: "Require one or more new requests, all served by the named mock.", Example: `the HTTP provider "bank" should have served only HTTP mock "authorize-payment"`,
	}, onlyMock.step(providers))
}

func (check providerCheck) step(providers map[string]provider) func(context.Context, stepport.Arguments) error {
	return func(ctx context.Context, args stepport.Arguments) error {
		if args.DocString != nil || args.Table != nil {
			return errors.New("unexpected argument for HTTP provider observation")
		}
		name := args.Values[0]
		p, ok := providers[name]
		if !ok {
			return fmt.Errorf("unknown HTTP provider %q", name)
		}
		scoped := ctx.Value(observationsKey{}).(observations)
		key := p.instance()
		o := scoped[key]
		if check == observeProvider && o != nil {
			return fmt.Errorf("HTTP provider %q is already being observed", name)
		}
		if check != observeProvider && o == nil {
			return fmt.Errorf("HTTP provider %q is not being observed", name)
		}
		var mock string
		var allowed []string
		if check == onlyMock {
			mock = args.Values[1]
			active := ctx.Value(activeKey{}).(activeMocks)
			allowed = p.mappingIDs(active[mock])
			if len(allowed) == 0 {
				return fmt.Errorf("HTTP mock %q is not enabled on HTTP provider %q", mock, name)
			}
		}
		current, err := p.snapshot(ctx)
		if err != nil {
			return fmt.Errorf("HTTP provider %q: journal unavailable: %w", name, err)
		}
		if check == observeProvider {
			scoped[key] = &observation{baseline: current, previous: current}
			return nil
		}
		if err := o.verify(current, check, mock, allowed); err != nil {
			return fmt.Errorf("HTTP provider %q: %w", name, err)
		}
		return nil
	}
}

func (o *observation) verify(current snapshot, check providerCheck, mock string, allowed []string) error {
	// Never advance the baseline. Retain the latest complete snapshot to
	// detect loss or replacement even of traffic seen after the baseline.
	for id, mapping := range o.previous {
		if now, ok := current[id]; !ok || now != mapping {
			return errors.New("journal unavailable: an earlier event disappeared or changed")
		}
	}
	o.previous = current
	total := len(current) - len(o.baseline)
	var unexpected int
	for id, mapping := range current {
		if _, preexisting := o.baseline[id]; preexisting {
			continue
		}
		if check == matchedProvider && mapping == "" || check == onlyMock && !slices.Contains(allowed, mapping) {
			unexpected++
		}
	}
	switch {
	case check == silentProvider && total != 0:
		return diagnostic.Compare(fmt.Errorf("expected 0 requests, got %d", total), "calls", "exactly", 0, int64(total))
	case check == matchedProvider && unexpected != 0:
		return diagnostic.Compare(fmt.Errorf("expected 0 unmatched requests, got %d", unexpected), "unmatched", "exactly", 0, int64(unexpected))
	case check == onlyMock && total == 0:
		return diagnostic.Compare(fmt.Errorf("expected at least one request to HTTP mock %q, got 0", mock), "calls", "at least", 1, 0)
	case check == onlyMock && unexpected != 0:
		return diagnostic.Compare(fmt.Errorf("expected only HTTP mock %q, got %d outside the mock", mock, unexpected), "outside", "exactly", 0, int64(unexpected))
	}
	return nil
}
