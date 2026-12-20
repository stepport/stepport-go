package httpclient

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
)

func registerMeasurements(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpclient.size", Pattern: "the HTTP response body should be {int} bytes",
		Usage:   "Check the exact number of body bytes read by the client.",
		Example: "the HTTP response body should be 5 bytes",
	}, exact.checkSize)
	r.Step(stepport.Step{
		ID: "httpclient.sizeMinimum", Pattern: "the HTTP response body should be at least {int} bytes",
		Usage:   "Check the inclusive minimum size of the selected response body.",
		Example: "the HTTP response body should be at least 4 bytes",
	}, minimum.checkSize)
	r.Step(stepport.Step{
		ID: "httpclient.sizeMaximum", Pattern: "the HTTP response body should be at most {int} bytes",
		Usage:   "Check the inclusive maximum size of the selected response body.",
		Example: "the HTTP response body should be at most 4 bytes",
	}, maximum.checkSize)
	r.Step(stepport.Step{
		ID: "httpclient.timeMinimum", Pattern: "the HTTP response time for {string} should be at least {string}",
		Usage:   "Check the inclusive minimum for a response milestone or body read duration.",
		Example: `the HTTP response time for "first body byte" should be at least "300ms"`,
	}, minimum.checkTime)
	r.Step(stepport.Step{
		ID: "httpclient.timeMaximum", Pattern: "the HTTP response time for {string} should be at most {string}",
		Usage:   "Check the inclusive maximum for a response milestone or body read duration.",
		Example: `the HTTP response time for "headers" should be at most "250ms"`,
	}, maximum.checkTime)
}

type bound string

const (
	exact   bound = "exactly"
	minimum bound = "at least"
	maximum bound = "at most"
)

func (b bound) accepts(got, want int64) bool {
	return got == want || (b == minimum && got > want) || (b == maximum && got < want)
}

func (b bound) checkSize(ctx context.Context, args stepport.Arguments) error {
	if args.DocString != nil || args.Table != nil {
		return errors.New("unexpected argument for HTTP response body size")
	}
	want, err := strconv.ParseInt(args.Values[0], 10, 64)
	if err != nil || want < 0 {
		return errors.New("HTTP response byte count out of range")
	}
	body, err := responseBody(ctx)
	if err != nil {
		return err
	}
	if !b.accepts(int64(len(body)), want) {
		return diagnostic.Compare(fmt.Errorf("expected HTTP response body of %s %d bytes, got %d", b, want, len(body)), "bytes", string(b), want, int64(len(body)))
	}
	return nil
}

func (b bound) checkTime(ctx context.Context, args stepport.Arguments) error {
	if args.DocString != nil || args.Table != nil {
		return errors.New("unexpected argument for HTTP response time")
	}
	want, err := time.ParseDuration(args.Values[1])
	if err != nil || want < 0 {
		return errors.New("expected a nonnegative HTTP response duration")
	}
	phase := args.Values[0]
	got, err := ctx.Value(stateKey{}).(*state).last.duration(phase)
	if err != nil {
		return err
	}
	if !b.accepts(int64(got), int64(want)) {
		return diagnostic.Compare(fmt.Errorf("expected HTTP response time for %s of %s %s, got %s", phase, b, want, got), "ns", string(b), int64(want), int64(got))
	}
	return nil
}

func (r response) duration(phase string) (time.Duration, error) {
	if r.status == 0 {
		return 0, diagnostic.Mark(diagnostic.Selection, errors.New("no HTTP response in this scenario"))
	}
	switch phase {
	case "first response byte":
		if r.firstByte == nil {
			return 0, diagnostic.Mark(diagnostic.Unavailable, errors.New("HTTP first response byte time unavailable without a transport sample"))
		}
		return *r.firstByte, nil
	case "headers":
		return r.headersAt, nil
	case "first body byte":
		if r.firstBody == nil {
			return 0, diagnostic.Mark(diagnostic.Unavailable, errors.New("HTTP first body byte time unavailable for an empty body"))
		}
		return *r.firstBody, nil
	case "body read":
		return r.elapsed - r.headersAt, nil
	case "completion":
		return r.elapsed, nil
	default:
		return 0, errors.New("unknown HTTP response time, expected first response byte, headers, first body byte, body read or completion")
	}
}
