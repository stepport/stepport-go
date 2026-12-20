package httpmock

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

// Read one snapshot for the activation and, optionally, a second activation
// on the same provider. The snapshot order is unspecified.
type attemptSource interface {
	attempts(context.Context, activation) ([]recordedAttempt, []recordedAttempt, error)
}

func registerAttemptChecks(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpmock.attemptStatus", Pattern: "the HTTP mock {string} attempt {int} should have recorded status {int}",
		Usage:   "Check the status recorded for one attempt, starting at one.",
		Example: `the HTTP mock "customer-recovers" attempt 1 should have recorded status 503`,
	}, attemptStatus.check)
	r.Step(stepport.Step{
		ID: "httpmock.attemptHeader", Pattern: "the HTTP mock {string} attempt {int} should have recorded header {string} equal to {string}",
		Usage:   "Check one response header value recorded for this attempt.",
		Example: `the HTTP mock "customer-recovers" attempt 2 should have recorded header "Content-Type" equal to "application/json"`,
	}, attemptHeader.check)
	r.Step(stepport.Step{
		ID: "httpmock.attemptBody", Pattern: "the HTTP mock {string} attempt {int} recorded body should match {string}",
		Usage:   "Compare the recorded response body for one attempt with a fixture.",
		Example: `the HTTP mock "customer-recovers" attempt 2 recorded body should match "responses/customer.json"`,
	}, attemptBody.check)
	r.Step(stepport.Step{
		ID: "httpmock.attemptRequest", Pattern: "the HTTP mock {string} attempt {int} request should match {string}",
		Usage:   "Compare the request for one attempt with a JSON or YAML fixture.",
		Example: `the HTTP mock "customer-recovers" attempt 2 request should match "requests/customer-lookup.yaml"`,
	}, attemptRequest.check)
	r.Step(stepport.Step{
		ID: "httpmock.attemptParts", Pattern: "the HTTP mock {string} attempt {int} multipart parts should match {string}",
		Usage:   "Check ordered part metadata and digests from the captured request bytes.",
		Example: `the HTTP mock "attachments" attempt 1 multipart parts should match "requests/parts.json"`,
	}, attemptParts.check)
	r.Step(stepport.Step{
		ID: "httpmock.attemptFault", Pattern: "the HTTP mock {string} attempt {int} should have recorded fault {string}",
		Usage:   "Check the transport fault recorded for one attempt.",
		Example: `the HTTP mock "broken-bank" attempt 1 should have recorded fault "emptyResponse"`,
	}, attemptFault.check)
	r.Step(stepport.Step{
		ID: "httpmock.before", Pattern: "the HTTP mock {string} should have been called before HTTP mock {string}",
		Usage:   "Require all calls to the first mock to precede all calls to the second on one provider.",
		Example: `the HTTP mock "probe" should have been called before HTTP mock "receipt"`,
	}, checkBefore)
}

type attemptCheck int

const (
	attemptStatus attemptCheck = iota
	attemptHeader
	attemptBody
	attemptRequest
	attemptFault
	attemptParts
	attemptSize
	attemptSizeMinimum
	attemptSizeMaximum
	serviceMinimum
	serviceMaximum
	spacingMinimum
	spacingMaximum
)

func attemptJournal(ctx context.Context, args stepport.Arguments) (attemptSource, error) {
	if args.DocString != nil || args.Table != nil {
		return nil, errors.New("unexpected argument for HTTP mock attempt")
	}
	name := args.Values[0]
	active := ctx.Value(activeKey{}).(activeMocks)
	if active[name] == nil {
		return nil, diagnostic.Mark(diagnostic.Reference, fmt.Errorf("HTTP mock %q is not enabled", name))
	}
	source, ok := active[name].(attemptSource)
	if !ok {
		return nil, diagnostic.Mark(diagnostic.Unavailable, fmt.Errorf("HTTP mock %q: attempt evidence unavailable", name))
	}
	return source, nil
}

func (check attemptCheck) check(ctx context.Context, args stepport.Arguments) error {
	source, err := attemptJournal(ctx, args)
	if err != nil {
		return err
	}
	name := args.Values[0]
	n, err := strconv.Atoi(args.Values[1])
	if err != nil || n < 1 {
		return fmt.Errorf("HTTP mock %q: expected a positive attempt number", name)
	}
	calls, _, err := source.attempts(ctx, nil)
	if err != nil {
		return fmt.Errorf("HTTP mock %q attempt %d: %w", name, n, err)
	}
	if n > len(calls) {
		return diagnostic.Mark(diagnostic.Selection, fmt.Errorf("HTTP mock %q attempt %d: recorded call count is %d", name, n, len(calls)))
	}
	if err := orderAttempts(calls); err != nil {
		return fmt.Errorf("HTTP mock %q attempt %d: %w", name, n, err)
	}
	sc, _ := stepport.FromContext(ctx)
	if err := check.compare(sc, calls, n-1, args.Values[2:]); err != nil {
		return fmt.Errorf("HTTP mock %q attempt %d: %w", name, n, err)
	}
	return nil
}

func (check attemptCheck) compare(sc *stepport.Scenario, calls []recordedAttempt, index int, args []string) error {
	a := calls[index]
	switch check {
	case attemptSize, attemptSizeMinimum, attemptSizeMaximum:
		return check.requestSize(a, args[0])
	case serviceMinimum, serviceMaximum, spacingMinimum, spacingMaximum:
		return check.providerTime(calls, index, args[0])
	case attemptParts:
		return a.checkParts(sc, args[0])
	case attemptRequest:
		if a.request.Method == "" || a.request.Headers == nil {
			return diagnostic.Mark(diagnostic.Unavailable, errors.New("recorded request unavailable"))
		}
		if err := checkRequest(sc, a.request, args); err != nil {
			return errors.New("recorded request did not match the fixture")
		}
		return nil
	}
	if a.responseErr != nil {
		return a.responseErr
	}
	if check == attemptFault {
		if args[0] != "emptyResponse" && args[0] != "connectionReset" {
			return errors.New("expected emptyResponse or connectionReset")
		}
		if a.fault != args[0] {
			return errors.New("recorded fault mismatch")
		}
		return nil
	}
	if a.fault != "" {
		return diagnostic.Mark(diagnostic.Unavailable, errors.New("HTTP response unavailable for a recorded fault"))
	}
	switch check {
	case attemptStatus:
		want, err := strconv.Atoi(args[0])
		if err != nil || want < 100 || want > 599 {
			return errors.New("expected a status from 100 to 599")
		}
		if a.status != want {
			return diagnostic.Compare(fmt.Errorf("expected recorded status %d, got %d", want, a.status), "status", "exactly", int64(want), int64(a.status))
		}
	case attemptHeader:
		if a.headers == nil {
			return diagnostic.Mark(diagnostic.Unavailable, errors.New("recorded response headers unavailable"))
		}
		if !httpconfig.Token(args[0]) {
			return errors.New("invalid header name")
		}
		want, err := sc.Interpolate(args[1])
		if err != nil {
			return errors.New("invalid response header expectation")
		}
		if values := a.headers.Values(args[0]); len(values) != 1 || values[0] != want {
			return errors.New("expected one matching recorded response header value")
		}
	case attemptBody:
		if a.bodyErr != nil {
			return a.bodyErr
		}
		var value any
		switch strings.ToLower(path.Ext(args[0])) {
		case ".json", ".yaml", ".yml":
			// As with client responses, a structured fixture expects JSON
			// unless the recorded media type explicitly indicates YAML.
			var err error
			value, err = (recordedRequest{Headers: a.headers, Body: a.body}).bodyValue(true)
			if err != nil {
				return errors.New("invalid structured response body")
			}
		case ".xml", ".text", ".txt":
			value = string(a.body)
		default:
			return errors.New("expected a JSON, YAML, XML or text fixture")
		}
		if err := sc.MatchFixture(args[0], value); err != nil {
			return errors.New("recorded response body did not match the fixture")
		}
	}
	return nil
}

// A unique chain of observed transitions establishes matching order even
// when a provider clock cannot distinguish two events. It says nothing
// about the order in which the caller finished reading the replies.
func orderAttempts(calls []recordedAttempt) error {
	if len(calls) < 2 {
		return nil
	}
	slices.SortFunc(calls, func(a, b recordedAttempt) int { return cmp.Compare(a.position, b.position) })
	chain := true
	for i, a := range calls {
		if a.length != len(calls) || a.position != i+1 {
			chain = false
			break
		}
	}
	if chain {
		var latestStart int64
		for _, a := range calls {
			if a.timed {
				if a.end < latestStart {
					return diagnostic.Mark(diagnostic.Unavailable, errors.New("ambiguous attempt order: conflicting evidence"))
				}
				latestStart = max(latestStart, a.start)
			}
		}
		return nil
	}
	slices.SortFunc(calls, func(a, b recordedAttempt) int { return cmp.Compare(a.start, b.start) })
	for i, a := range calls {
		if !a.timed {
			return diagnostic.Mark(diagnostic.Unavailable, errors.New("attempt order unavailable: missing timing"))
		}
		if i > 0 && calls[i-1].end >= a.start {
			return diagnostic.Mark(diagnostic.Unavailable, errors.New("ambiguous attempt order: tied or overlapping intervals"))
		}
	}
	return nil
}

func checkBefore(ctx context.Context, args stepport.Arguments) error {
	source, err := attemptJournal(ctx, args)
	if err != nil {
		return err
	}
	first, second := args.Values[0], args.Values[1]
	if first == second {
		return errors.New("expected two distinct HTTP mocks")
	}
	other := ctx.Value(activeKey{}).(activeMocks)[second]
	if other == nil {
		return diagnostic.Mark(diagnostic.Reference, fmt.Errorf("HTTP mock %q is not enabled", second))
	}
	left, right, err := source.attempts(ctx, other)
	if err == nil {
		err = before(left, right)
	}
	if err != nil {
		return fmt.Errorf("HTTP mock %q before %q: %w", first, second, err)
	}
	return nil
}

func before(left, right []recordedAttempt) error {
	if len(left) == 0 || len(right) == 0 {
		return errors.New("expected at least one call to each mock")
	}
	lastStart, lastEnd := left[0].start, left[0].end
	firstStart, firstEnd := right[0].start, right[0].end
	for _, a := range left {
		if !a.timed {
			return diagnostic.Mark(diagnostic.Unavailable, errors.New("call order unavailable: missing timing"))
		}
		lastStart, lastEnd = max(lastStart, a.start), max(lastEnd, a.end)
	}
	for _, a := range right {
		if !a.timed {
			return diagnostic.Mark(diagnostic.Unavailable, errors.New("call order unavailable: missing timing"))
		}
		firstStart, firstEnd = min(firstStart, a.start), min(firstEnd, a.end)
	}
	if firstEnd < lastStart {
		return errors.New("a call to the second mock preceded a call to the first")
	}
	if lastEnd >= firstStart {
		return errors.New("ambiguous call order: tied or overlapping intervals")
	}
	return nil
}
