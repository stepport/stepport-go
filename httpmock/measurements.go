package httpmock

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
)

func registerMeasurements(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpmock.attemptSize", Pattern: "the HTTP mock {string} attempt {int} request body should be {int} bytes",
		Usage:   "Check the exact number of request body bytes captured by the provider.",
		Example: `the HTTP mock "probe" attempt 1 request body should be 67 bytes`,
	}, attemptSize.check)
	r.Step(stepport.Step{
		ID: "httpmock.attemptSizeMinimum", Pattern: "the HTTP mock {string} attempt {int} request body should be at least {int} bytes",
		Usage:   "Require a minimum number of captured request body bytes.",
		Example: `the HTTP mock "probe" attempt 1 request body should be at least 67 bytes`,
	}, attemptSizeMinimum.check)
	r.Step(stepport.Step{
		ID: "httpmock.attemptSizeMaximum", Pattern: "the HTTP mock {string} attempt {int} request body should be at most {int} bytes",
		Usage:   "Limit the number of captured request body bytes.",
		Example: `the HTTP mock "probe" attempt 1 request body should be at most 67 bytes`,
	}, attemptSizeMaximum.check)
	r.Step(stepport.Step{
		ID: "httpmock.serviceMinimum", Pattern: "the HTTP mock {string} attempt {int} service time should be at least {string}",
		Usage:   "Require a minimum service duration recorded by the provider.",
		Example: `the HTTP mock "customer-recovers" attempt 1 service time should be at least "50ms"`,
	}, serviceMinimum.check)
	r.Step(stepport.Step{
		ID: "httpmock.serviceMaximum", Pattern: "the HTTP mock {string} attempt {int} service time should be at most {string}",
		Usage:   "Limit the service duration recorded by the provider.",
		Example: `the HTTP mock "customer-recovers" attempt 1 service time should be at most "2s"`,
	}, serviceMaximum.check)
	r.Step(stepport.Step{
		ID: "httpmock.spacingMinimum", Pattern: "the HTTP mock {string} attempt {int} should start at least {string} after the previous attempt started",
		Usage:   "Require a minimum start-to-start interval on one provider clock.",
		Example: `the HTTP mock "customer-recovers" attempt 2 should start at least "50ms" after the previous attempt started`,
	}, spacingMinimum.check)
	r.Step(stepport.Step{
		ID: "httpmock.spacingMaximum", Pattern: "the HTTP mock {string} attempt {int} should start at most {string} after the previous attempt started",
		Usage:   "Limit the start-to-start interval on one provider clock.",
		Example: `the HTTP mock "customer-recovers" attempt 2 should start at most "2s" after the previous attempt started`,
	}, spacingMaximum.check)
}

func (check attemptCheck) requestSize(a recordedAttempt, raw string) error {
	want, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || want < 0 {
		return errors.New("expected a nonnegative request body byte count")
	}
	if !a.requestBytesKnown {
		return diagnostic.Mark(diagnostic.Unavailable, errors.New("captured request body bytes unavailable"))
	}
	return check.compareMeasurement("captured request body size", " bytes", int64(len(a.request.Body)), want)
}

func (a recordedAttempt) completedReply() bool {
	return a.timed && a.responseErr == nil && a.fault == ""
}

func (check attemptCheck) providerTime(calls []recordedAttempt, index int, raw string) error {
	bound, err := time.ParseDuration(raw)
	if err != nil || bound < 0 || bound%time.Millisecond != 0 {
		return errors.New("expected a nonnegative provider duration in whole milliseconds")
	}
	current := calls[index]
	if !current.completedReply() {
		return diagnostic.Mark(diagnostic.Unavailable, errors.New("provider timing unavailable: expected a completed HTTP reply"))
	}
	// Compare in milliseconds throughout. Converting provider timestamps or
	// large differences to nanoseconds could overflow a time.Duration.
	if check == serviceMinimum || check == serviceMaximum {
		return check.compareMeasurement("provider service time", "ms", current.end-current.start, bound.Milliseconds())
	}
	if index == 0 {
		return diagnostic.Mark(diagnostic.Selection, errors.New("provider start spacing requires a previous attempt"))
	}
	previous := calls[index-1]
	if !previous.completedReply() {
		return diagnostic.Mark(diagnostic.Unavailable, errors.New("provider start spacing unavailable: previous reply incomplete or faulted"))
	}
	// The mapping sequence can establish attempt order even if service
	// intervals overlap. Only distinct, increasing arrival times establish
	// spacing. The end of the previous reply is irrelevant to this measure.
	if previous.start >= current.start {
		return diagnostic.Mark(diagnostic.Unavailable, errors.New("provider start spacing unavailable: tied or reversed starts"))
	}
	return check.compareMeasurement("provider start spacing", "ms", current.start-previous.start, bound.Milliseconds())
}

func (check attemptCheck) compareMeasurement(measure, unit string, got, want int64) error {
	var relation string
	switch {
	case check == attemptSize && got != want:
		relation = "exactly"
	case (check == attemptSizeMinimum || check == serviceMinimum || check == spacingMinimum) && got < want:
		relation = "at least"
	case (check == attemptSizeMaximum || check == serviceMaximum || check == spacingMaximum) && got > want:
		relation = "at most"
	default:
		return nil
	}
	err := fmt.Errorf("expected %s of %s %d%s, got %d%s", measure, relation, want, unit, got, unit)
	return diagnostic.Compare(err, strings.TrimSpace(unit), relation, want, got)
}
