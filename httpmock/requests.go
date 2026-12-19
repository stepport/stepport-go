package httpmock

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

func registerRequestChecks(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpmock.everyHeader", Pattern: "every request to HTTP mock {string} should have header {string} equal to {string}",
		Usage:   "Require one exact header value on every request to this mock.",
		Example: `every request to HTTP mock "customer-recovers" should have header "X-Correlation-ID" equal to "${traceId}"`,
	}, everyHeader)
	r.Step(stepport.Step{
		ID: "httpmock.omitHeader", Pattern: "every request to HTTP mock {string} should omit header {string}",
		Usage:   "Require the header to be absent on every request to this mock.",
		Example: `every request to HTTP mock "customer-recovers" should omit header "Authorization"`,
	}, everyHeader)
	r.Step(stepport.Step{
		ID: "httpmock.everyRequest", Pattern: "every request to HTTP mock {string} should match {string}",
		Usage:   "Compare every request to this mock with a JSON or YAML fixture.",
		Example: `every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"`,
	}, everyRequest)
	r.Step(stepport.Step{
		ID: "httpmock.saveHeaderMatching", Pattern: "I save header {string} from HTTP mock {string} request matching {string} as {string}",
		Usage:   "Save a single header value from the only request matching a fixture.",
		Example: `I save header "X-Channel" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "capturedChannel"`,
	}, captureMatching(requestHeader))
	r.Step(stepport.Step{
		ID: "httpmock.saveFieldMatching", Pattern: "I save field {string} from HTTP mock {string} request matching {string} as {string}",
		Usage:   "Save one JSONPath or XPath result from the only request matching a fixture.",
		Example: `I save field "$.amount" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selectedAmount"`,
	}, captureMatching(recordedRequest.field))
}

// An ID-only event contributes to a count, but cannot be ignored when
// proving uniqueness or absence. An explicitly empty header map is valid.
func inspectableRequests(ctx context.Context, args stepport.Arguments) ([]recordedRequest, error) {
	calls, err := recordedCalls(ctx, args)
	if err != nil {
		return nil, err
	}
	for _, call := range calls {
		if call.Method == "" || call.Headers == nil {
			return nil, fmt.Errorf("HTTP mock %q: recorded request details unavailable", args.Values[0])
		}
	}
	return calls, nil
}

func everyHeader(ctx context.Context, args stepport.Arguments) error {
	name, header := args.Values[0], args.Values[1]
	if !httpconfig.Token(header) {
		return errors.New("invalid header name")
	}
	calls, err := inspectableRequests(ctx, args)
	if err != nil {
		return err
	}
	if len(calls) == 0 {
		return fmt.Errorf("HTTP mock %q: expected at least one request, got 0", name)
	}
	header = http.CanonicalHeaderKey(header)
	if len(args.Values) == 2 {
		for _, call := range calls {
			if _, present := call.Headers[header]; present {
				return fmt.Errorf("HTTP mock %q: expected header %q to be absent on every request", name, header)
			}
		}
		return nil
	}
	sc, _ := stepport.FromContext(ctx)
	want, err := sc.Interpolate(args.Values[2])
	if err != nil {
		return fmt.Errorf("HTTP mock %q: invalid header expectation", name)
	}
	for _, call := range calls {
		values := call.Headers[header]
		if len(values) != 1 || values[0] != want {
			return fmt.Errorf("HTTP mock %q: expected one matching value for header %q on every request", name, header)
		}
	}
	return nil
}

func everyRequest(ctx context.Context, args stepport.Arguments) error {
	calls, matches, err := matchRequests(ctx, args)
	if err != nil {
		return err
	}
	if len(calls) == 0 {
		return fmt.Errorf("HTTP mock %q: expected at least one request, got 0", args.Values[0])
	}
	if len(matches) != len(calls) {
		return fmt.Errorf("HTTP mock %q: %d of %d requests matched the fixture", args.Values[0], len(matches), len(calls))
	}
	return nil
}

// Use a single journal read and a single rendered expectation. Decode every
// candidate before selecting one, so an invalid body cannot hide a duplicate.
func matchRequests(ctx context.Context, args stepport.Arguments) ([]recordedRequest, []int, error) {
	name, file := args.Values[0], args.Values[1]
	switch strings.ToLower(path.Ext(file)) {
	case ".json", ".yaml", ".yml":
	default:
		return nil, nil, errors.New("expected a JSON or YAML request fixture")
	}
	calls, err := inspectableRequests(ctx, args)
	if err != nil {
		return nil, nil, err
	}
	candidates := make([]any, len(calls))
	for i, call := range calls {
		candidates[i], err = call.fixtureValue()
		if err != nil {
			return nil, nil, fmt.Errorf("HTTP mock %q: invalid recorded request body", name)
		}
	}
	sc, _ := stepport.FromContext(ctx)
	matches, err := sc.MatchFixtureCandidates(file, candidates)
	if err != nil {
		return nil, nil, fmt.Errorf("HTTP mock %q: cannot evaluate request fixture", name)
	}
	return calls, matches, nil
}

func captureMatching(read func(recordedRequest, string) (any, error)) func(context.Context, stepport.Arguments) error {
	return func(ctx context.Context, args stepport.Arguments) error {
		key, name, dest := args.Values[0], args.Values[1], args.Values[3]
		args.Values = args.Values[1:3]
		calls, matches, err := matchRequests(ctx, args)
		if err != nil {
			return err
		}
		if len(matches) != 1 {
			return fmt.Errorf("HTTP mock %q: expected one matching request, got %d", name, len(matches))
		}
		value, err := read(calls[matches[0]], key)
		if err != nil {
			return fmt.Errorf("HTTP mock %q: expected one value on the selected request", name)
		}
		sc, _ := stepport.FromContext(ctx)
		return sc.Set(dest, value)
	}
}

func requestHeader(req recordedRequest, name string) (any, error) {
	if !httpconfig.Token(name) {
		return nil, errors.New("invalid header name")
	}
	values := req.Headers.Values(name)
	if len(values) != 1 {
		return nil, errors.New("expected one header value")
	}
	return values[0], nil
}
