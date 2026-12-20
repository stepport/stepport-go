package httpmock

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

func registerChecks(r *stepport.Registry) {
	registerAttemptChecks(r)
	registerMeasurements(r)
	registerRequestChecks(r)
	registerWindowChecks(r)
	r.Step(stepport.Step{
		ID: "httpmock.once", Pattern: "the HTTP mock {string} should have been called once",
		Usage: "Check that the active mock served exactly one request.", Example: `the HTTP mock "authorize-payment" should have been called once`,
	}, func(ctx context.Context, args stepport.Arguments) error {
		return checkCount(ctx, args, 1)
	})
	r.Step(stepport.Step{
		ID: "httpmock.none", Pattern: "the HTTP mock {string} should not have been called",
		Usage: "Check that the active mock has served no requests so far.", Example: `the HTTP mock "authorize-payment" should not have been called`,
	}, func(ctx context.Context, args stepport.Arguments) error {
		return checkCount(ctx, args, 0)
	})
	r.Step(stepport.Step{
		ID: "httpmock.eventually", Pattern: "the HTTP mock {string} should receive a call within {string}",
		Usage: "Wait for at least one call since activation.", Example: `the HTTP mock "notify-customer" should receive a call within "2s"`,
	}, callWithin)
	r.Step(stepport.Step{
		ID: "httpmock.never", Pattern: "the HTTP mock {string} should receive no calls for {string}",
		Usage: "Require zero calls since activation through the end of the observation window.", Example: `the HTTP mock "notify-customer" should receive no calls for "2s"`,
	}, noCallsFor)
	r.Step(stepport.Step{
		ID: "httpmock.countExact", Pattern: "the HTTP mock {string} call count should equal {int}",
		Usage: "Check the current call count once, including zero and one.", Example: `the HTTP mock "authorize-payment" call count should equal 1`,
	}, func(ctx context.Context, args stepport.Arguments) error {
		n, err := strconv.Atoi(args.Values[1])
		if err != nil || n < 0 {
			return errors.New("HTTP mock call count out of range")
		}
		return checkCount(ctx, args, n)
	})
	r.Step(stepport.Step{
		ID: "httpmock.count", Pattern: "the HTTP mock {string} should have been called {int} times",
		Usage: "Check the exact number of requests served by the active mock.", Example: `the HTTP mock "customer-recovers" should have been called 2 times`,
	}, func(ctx context.Context, args stepport.Arguments) error {
		n, err := strconv.Atoi(args.Values[1])
		if err != nil {
			return errors.New("HTTP mock call count out of range")
		}
		if n < 2 {
			return errors.New("use once for one call or the negative form for zero calls")
		}
		return checkCount(ctx, args, n)
	})
	r.Step(stepport.Step{
		ID: "httpmock.header", Pattern: "the HTTP mock {string} request header {string} should equal {string}",
		Usage: "Compare a single header value on the only recorded request.", Example: `the HTTP mock "authorize-payment" request header "X-Correlation-ID" should equal "${traceId}"`,
	}, inspectOne(checkHeader))
	r.Step(stepport.Step{
		ID: "httpmock.field", Pattern: "the HTTP mock {string} request field {string} should equal {string}",
		Usage: "Compare one JSONPath or XPath result from the only recorded request.", Example: `the HTTP mock "authorize-payment" request field "$.customerId" should equal "${customerId}"`,
	}, inspectOne(checkField))
	r.Step(stepport.Step{
		ID: "httpmock.save", Pattern: "I save the HTTP mock {string} request field {string} as {string}",
		Usage: "Save one JSONPath or XPath result from the only recorded request.", Example: `I save the HTTP mock "probe" request field "$.amount" as "capturedAmount"`,
	}, inspectOne(saveField))
	r.Step(stepport.Step{
		ID: "httpmock.request", Pattern: "the HTTP mock {string} request should match {string}",
		Usage: "Compare the only recorded request with a JSON or YAML fixture.", Example: `the HTTP mock "probe" request should match "requests/bank-probe.yaml"`,
	}, inspectOne(checkRequest))
}

func recordedCalls(ctx context.Context, args stepport.Arguments) ([]recordedRequest, error) {
	if args.DocString != nil || args.Table != nil {
		return nil, errors.New("unexpected argument for HTTP mock inspection")
	}
	name := args.Values[0]
	mock, ok := ctx.Value(activeKey{}).(activeMocks)[name]
	if !ok {
		return nil, diagnostic.Mark(diagnostic.Reference, fmt.Errorf("HTTP mock %q is not enabled", name))
	}
	calls, err := mock.calls(ctx)
	if err != nil {
		return nil, fmt.Errorf("inspect HTTP mock %q: %w", name, err)
	}
	return calls, nil
}

func checkCount(ctx context.Context, args stepport.Arguments, want int) error {
	calls, err := recordedCalls(ctx, args)
	if err != nil {
		return err
	}
	if len(calls) != want {
		unit := "calls"
		if want == 1 {
			unit = "call"
		}
		return diagnostic.Compare(fmt.Errorf("HTTP mock %q: expected %d %s, got %d", args.Values[0], want, unit, len(calls)), "calls", "exactly", int64(want), int64(len(calls)))
	}
	return nil
}

// Do not pick a request based on journal order. Different providers may
// return concurrent calls or calls in a sequence in different orders.
func inspectOne(check func(*stepport.Scenario, recordedRequest, []string) error) func(context.Context, stepport.Arguments) error {
	return func(ctx context.Context, args stepport.Arguments) error {
		calls, err := recordedCalls(ctx, args)
		if err != nil {
			return err
		}
		name := args.Values[0]
		if len(calls) != 1 {
			return diagnostic.Mark(diagnostic.Selection, fmt.Errorf("HTTP mock %q: expected one request, got %d", name, len(calls)))
		}
		if calls[0].Method == "" {
			return diagnostic.Mark(diagnostic.Unavailable, fmt.Errorf("HTTP mock %q: recorded request details unavailable", name))
		}
		sc, _ := stepport.FromContext(ctx)
		if err := check(sc, calls[0], args.Values[1:]); err != nil {
			return fmt.Errorf("HTTP mock %q request: %w", name, err)
		}
		return nil
	}
}

func checkHeader(sc *stepport.Scenario, req recordedRequest, args []string) error {
	if !httpconfig.Token(args[0]) {
		return errors.New("invalid header name")
	}
	values := req.Headers.Values(args[0])
	if len(values) != 1 {
		return fmt.Errorf("expected one value for header %q, got %d", args[0], len(values))
	}
	want, err := sc.Interpolate(args[1])
	if err != nil {
		return err
	}
	if values[0] != want {
		return fmt.Errorf("value mismatch for header %q", args[0])
	}
	return nil
}

func checkField(sc *stepport.Scenario, req recordedRequest, args []string) error {
	got, err := req.field(args[0])
	if err != nil {
		return err
	}
	want, err := sc.Render(args[1])
	if err != nil {
		return err
	}
	// A selector may have removed a sensitive parent key.
	if err := sc.Match(want, got, stepport.MatchOptions{Literal: true}); err != nil {
		return fmt.Errorf("field %s: value mismatch", args[0])
	}
	return nil
}

func saveField(sc *stepport.Scenario, req recordedRequest, args []string) error {
	value, err := req.field(args[0])
	if err != nil {
		return err
	}
	return sc.Set(args[1], value)
}

func (req recordedRequest) field(path string) (any, error) {
	var matches []any
	var err error
	switch {
	case strings.HasPrefix(path, "$"):
		body, decodeErr := req.bodyValue(true)
		if decodeErr != nil {
			return nil, decodeErr
		}
		matches, err = stepport.JSONPath(body, path)
	case strings.HasPrefix(path, "/"):
		matches, err = stepport.XPath(string(req.Body), path, nil)
	default:
		return nil, errors.New("expected JSONPath ($) or XPath (/)")
	}
	if err != nil {
		return nil, err
	}
	if len(matches) != 1 {
		return nil, fmt.Errorf("field %s: expected one match, got %d", path, len(matches))
	}
	return matches[0], nil
}

// JSONPath treats an unlabelled body as JSON. Whole-request fixtures
// preserve unlabelled text and distinguish an empty body from JSON null.
func (req recordedRequest) bodyValue(jsonPath bool) (any, error) {
	media, _, _ := mime.ParseMediaType(req.Headers.Get("Content-Type"))
	switch {
	case len(req.Body) == 0 && !jsonPath:
		return "", nil
	case media == "application/yaml" || media == "application/x-yaml" || media == "text/yaml" || media == "text/x-yaml" || strings.HasSuffix(media, "+yaml"):
		return fixture.DecodeYAML(req.Body)
	case jsonPath || media == "application/json" || strings.HasSuffix(media, "+json"):
		return fixture.Decode(req.Body)
	default:
		return string(req.Body), nil
	}
}

func checkRequest(sc *stepport.Scenario, req recordedRequest, args []string) error {
	switch strings.ToLower(path.Ext(args[0])) {
	case ".json", ".yaml", ".yml":
	default:
		return errors.New("expected a JSON or YAML request fixture")
	}
	value, err := req.fixtureValue()
	if err != nil {
		return err
	}
	return sc.MatchFixture(args[0], value)
}

func (req recordedRequest) fixtureValue() (map[string]any, error) {
	if req.Headers == nil {
		return nil, diagnostic.Mark(diagnostic.Unavailable, errors.New("recorded request headers unavailable"))
	}
	body, err := req.bodyValue(false)
	if err != nil {
		return nil, fmt.Errorf("body: %w", err)
	}
	cookies := make(map[string][]string)
	for _, c := range (&http.Request{Header: req.Headers}).Cookies() {
		cookies[c.Name] = append(cookies[c.Name], c.Value)
	}
	return map[string]any{
		"method":  req.Method,
		"path":    req.Path,
		"headers": multiValues(req.Headers),
		"query":   multiValues(req.Query),
		"cookies": multiValues(cookies),
		"body":    body,
	}, nil
}

func multiValues(fields map[string][]string) map[string]any {
	result := make(map[string]any, len(fields))
	for key, values := range fields {
		list := make([]any, len(values))
		for i, value := range values {
			list[i] = value
		}
		result[key] = list
	}
	return result
}
