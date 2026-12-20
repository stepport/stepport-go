package httpclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

func (c client) registerStreams(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpclient.openStream", Pattern: "I open HTTP stream {string} to {string}",
		Usage:   "Open one GET stream using a name and value table of format and limits.",
		Example: `I open HTTP stream "progress" to "GET /test/progress/${customerId}"`,
	}, c.openStream)
	r.Step(stepport.Step{
		ID: "httpclient.streamHeader", Pattern: "HTTP stream {string} header {string} should equal {string}",
		Usage:   "Compare one response header before reading the stream.",
		Example: `HTTP stream "progress" header "Content-Type" should equal "text/event-stream"`,
	}, streamHeader)
	r.Step(stepport.Step{
		ID: "httpclient.nextEvent", Pattern: "I read the next SSE event from HTTP stream {string}",
		Usage:   "Read one complete SSE event and make it current on this stream.",
		Example: `I read the next SSE event from HTTP stream "progress"`,
	}, nextEvent)
	r.Step(stepport.Step{
		ID: "httpclient.eventType", Pattern: "HTTP stream {string} event type should equal {string}",
		Usage:   "Check the current SSE event type without reading another event.",
		Example: `HTTP stream "progress" event type should equal "payment"`,
	}, eventAttribute("type"))
	r.Step(stepport.Step{
		ID: "httpclient.eventID", Pattern: "HTTP stream {string} event ID should equal {string}",
		Usage:   "Check the current SSE event ID without reading another event.",
		Example: `HTTP stream "progress" event ID should equal "${customerId}-1"`,
	}, eventAttribute("ID"))
	r.Step(stepport.Step{
		ID: "httpclient.streamEvent", Pattern: "HTTP stream {string} should deliver event {string} with ID {string}",
		Usage:   "Read one complete SSE event and compare its type and ID.",
		Example: `HTTP stream "progress" should deliver event "payment" with ID "${customerId}-1"`,
	}, streamEvent)
	r.Step(stepport.Step{
		ID: "httpclient.streamRecord", Pattern: "I read the next NDJSON record from HTTP stream {string}",
		Usage:   "Read one complete JSON document from a line-delimited stream.",
		Example: `I read the next NDJSON record from HTTP stream "export"`,
	}, streamRecord)
	r.Step(stepport.Step{
		ID: "httpclient.streamField", Pattern: "HTTP stream {string} field {string} should equal {string}",
		Usage:   "Check one JSONPath result in the current NDJSON record or SSE data.",
		Example: `HTTP stream "progress" field "$.status" should equal "PENDING"`,
	}, streamField)
	r.Step(stepport.Step{
		ID: "httpclient.streamEnd", Pattern: "HTTP stream {string} should end after {int} records",
		Usage:   "Check the exact record count, require EOF and collect trailers.",
		Example: `HTTP stream "progress" should end after 3 records`,
	}, streamEnd)
	r.Step(stepport.Step{
		ID: "httpclient.streamTrailer", Pattern: "HTTP stream {string} trailer {string} should equal {string}",
		Usage:   "Compare one trailer after a stream reaches EOF.",
		Example: `HTTP stream "export" trailer "X-Record-Count" should equal "3"`,
	}, streamTrailer)
	r.Step(stepport.Step{
		ID: "httpclient.cancelStream", Pattern: "I cancel HTTP stream {string}",
		Usage:   "Cancel the request and close the active response body.",
		Example: `I cancel HTTP stream "progress"`,
	}, cancelStream)
}

type streamLimits struct {
	format                      string
	total, first, idle          time.Duration
	bytes, recordBytes, records int
}

func readStreamLimits(ctx context.Context, args stepport.Arguments) (streamLimits, error) {
	l := streamLimits{
		total: time.Minute, first: 5 * time.Second, idle: 5 * time.Second,
		bytes: 8 << 20, recordBytes: 64 << 10, records: 1000,
	}
	seen := map[string]bool{}
	err := optionRows(ctx, args, func(name, raw string) error {
		if seen[name] {
			return errors.New("duplicate HTTP stream option")
		}
		seen[name] = true
		switch name {
		case "format":
			l.format = raw
		case "total", "first", "idle":
			d, err := time.ParseDuration(raw)
			if err != nil || d <= 0 {
				return errors.New("expected a positive HTTP stream duration")
			}
			target := map[string]*time.Duration{"total": &l.total, "first": &l.first, "idle": &l.idle}
			*target[name] = d
		case "bytes", "recordBytes", "records":
			n, err := strconv.Atoi(raw)
			target := map[string]*int{"bytes": &l.bytes, "recordBytes": &l.recordBytes, "records": &l.records}
			if err != nil || n <= 0 || n > *target[name] {
				return fmt.Errorf("expected HTTP stream %s between 1 and %d", name, *target[name])
			}
			*target[name] = n
		default:
			return errors.New("unknown HTTP stream option")
		}
		return nil
	})
	if err == nil && l.format != "sse" && l.format != "ndjson" {
		err = errors.New("expected HTTP stream format sse or ndjson")
	}
	return l, err
}

type responseStream struct {
	limits    streamLimits
	res       *http.Response
	reader    *recordReader
	interrupt context.CancelFunc
	stop      context.CancelFunc
	timer     *time.Timer
	count     int
	current   record
	finished  bool
	trailer   http.Header
}

func (c client) openStream(ctx context.Context, args stepport.Arguments) error {
	s := ctx.Value(stateKey{}).(*state)
	options, pending := s.pending, s.requestName
	s.pending, s.requestName, s.last, s.attempt = requestOptions{}, "", response{}, nil
	name := args.Values[0]
	if pending != "" || strings.TrimSpace(name) != name || name == "" || s.streams[name] != nil {
		return errors.New("expected one unique HTTP stream name and no pending request name")
	}
	if len(s.streams) >= 32 {
		return errors.New("at most 32 HTTP stream names per scenario")
	}
	limits, err := readStreamLimits(ctx, args)
	if err != nil {
		return err
	}

	// A heartbeat or partial line never resets the deadline for a logical record.
	total, stopTotal := context.WithTimeout(ctx, limits.total)
	active, cancel := context.WithCancel(total)
	timer := time.AfterFunc(limits.first, cancel)
	res, stop, err := c.startStream(active, args.Values[1], options)
	if err != nil {
		timer.Stop()
		cancel()
		stopTotal()
		if ctx.Err() == nil && errors.Is(err, context.Canceled) {
			return fmt.Errorf("first HTTP stream record: %w", context.DeadlineExceeded)
		}
		return err
	}
	stream := &responseStream{
		res: res, timer: timer, limits: limits,
		interrupt: cancel,
		stop:      func() { stop(); cancel(); stopTotal() },
		reader:    newRecordReader(res.Body, limits),
	}
	media, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode != http.StatusOK || err != nil ||
		(limits.format == "sse" && media != "text/event-stream") ||
		(limits.format == "ndjson" && media != "application/x-ndjson") {
		stream.close()
		err := fmt.Errorf("expected HTTP 200 with %s media type, got status %d", limits.format, res.StatusCode)
		if res.StatusCode == http.StatusOK {
			return diagnostic.Mark(diagnostic.Mismatch, err)
		}
		return diagnostic.Compare(err, "status", "exactly", 200, int64(res.StatusCode))
	}
	if s.streams == nil {
		s.streams = map[string]*responseStream{}
	}
	s.streams[name] = stream
	sc, _ := stepport.FromContext(ctx)
	sc.Cleanup(func(context.Context) error {
		stream.close()
		return nil
	})
	return nil
}

func (s *responseStream) close() {
	if s.stop != nil {
		s.timer.Stop()
		s.stop()
		s.res, s.reader, s.current = nil, nil, record{}
		s.timer, s.interrupt, s.stop = nil, nil, nil
	}
}

func lookupStream(ctx context.Context, args stepport.Arguments, completed bool) (*responseStream, error) {
	if args.DocString != nil || args.Table != nil {
		return nil, errors.New("unexpected argument for HTTP stream")
	}
	stream := ctx.Value(stateKey{}).(*state).streams[args.Values[0]]
	if stream == nil {
		return nil, diagnostic.Mark(diagnostic.Selection, errors.New("unknown HTTP stream"))
	}
	if completed {
		if !stream.finished {
			return nil, errors.New("HTTP stream trailers require successful completion")
		}
	} else if stream.stop == nil {
		return nil, diagnostic.Mark(diagnostic.Selection, errors.New("HTTP stream is closed"))
	}
	return stream, nil
}

func cancelStream(ctx context.Context, args stepport.Arguments) error {
	stream, err := lookupStream(ctx, args, false)
	if err == nil {
		stream.close()
	}
	return err
}

func streamHeader(ctx context.Context, args stepport.Arguments) error {
	s, err := lookupStream(ctx, args, false)
	if err != nil {
		return err
	}
	return compareStreamHeader(ctx, args, s.res.Header, "header")
}

func streamTrailer(ctx context.Context, args stepport.Arguments) error {
	s, err := lookupStream(ctx, args, true)
	if err != nil {
		return err
	}
	return compareStreamHeader(ctx, args, s.trailer, "trailer")
}

func compareStreamHeader(ctx context.Context, args stepport.Arguments, headers http.Header, kind string) error {
	key := args.Values[1]
	if !httpconfig.Token(key) {
		return errors.New("invalid HTTP stream header name")
	}
	args.Values = args.Values[1:]
	return checkHeaderValue(ctx, args, "stream "+kind, headers.Values(key))
}

// Pull exactly one record per step. No worker reads ahead while a caller
// verifies a field, releases a gate or decides to cancel the subscription.
func (s *responseStream) next(ctx context.Context, end bool) error {
	var item record
	err := ctx.Err()
	if err == nil && !end && s.count >= s.limits.records {
		// Only an explicit EOF probe may read beyond the last allowed record.
		err = errors.New("record limit exceeded")
	}
	if err == nil {
		// A later step can derive a shorter context than the one that opened
		// the GET. Cancel the transport if that step stops during a read.
		detach := context.AfterFunc(ctx, s.interrupt)
		item, err = s.reader.next()
		detach()
	}
	switch {
	case ctx.Err() != nil:
		err = ctx.Err()
	case !s.timer.Stop() || s.res.Request.Context().Err() != nil:
		err = context.DeadlineExceeded
	case err == io.EOF && end:
		s.finished = true
		s.trailer = s.res.Trailer.Clone()
		s.close()
		return nil
	case err == io.EOF:
		err = errors.New("unexpected end of stream")
	case err == nil && end:
		err = errors.New("expected end of stream")
	}
	if err != nil {
		s.close()
		return fmt.Errorf("HTTP stream record %d: %w", s.count+1, err)
	}
	s.count++
	s.current = item
	s.timer.Reset(s.limits.idle)
	return nil
}

func streamRecord(ctx context.Context, args stepport.Arguments) error {
	s, err := lookupStream(ctx, args, false)
	if err != nil {
		return err
	}
	if s.limits.format != "ndjson" {
		return errors.New("expected an NDJSON stream")
	}
	return s.next(ctx, false)
}

func lookupSSE(ctx context.Context, args stepport.Arguments) (*responseStream, error) {
	s, err := lookupStream(ctx, args, false)
	if err != nil {
		return nil, err
	}
	if s.limits.format != "sse" {
		return nil, diagnostic.Mark(diagnostic.Selection, errors.New("expected an SSE stream"))
	}
	return s, nil
}

func nextEvent(ctx context.Context, args stepport.Arguments) error {
	s, err := lookupSSE(ctx, args)
	if err != nil {
		return err
	}
	return s.next(ctx, false)
}

func eventAttribute(field string) func(context.Context, stepport.Arguments) error {
	return func(ctx context.Context, args stepport.Arguments) error {
		s, err := lookupSSE(ctx, args)
		if err != nil {
			return err
		}
		if s.count == 0 {
			return diagnostic.Mark(diagnostic.Selection, errors.New("read an SSE event first"))
		}
		sc, _ := stepport.FromContext(ctx)
		want, err := sc.Interpolate(args.Values[1])
		if err != nil {
			return err
		}
		got := s.current.kind
		if field == "ID" {
			got = s.current.id
		}
		if got != want {
			return diagnostic.Mark(diagnostic.Mismatch, fmt.Errorf("HTTP stream record %d: event %s mismatch", s.count, field))
		}
		return nil
	}
}

func streamEvent(ctx context.Context, args stepport.Arguments) error {
	s, err := lookupSSE(ctx, args)
	if err != nil {
		return err
	}
	// Resolve both expectations before consuming input, as in the original form.
	sc, _ := stepport.FromContext(ctx)
	kind, err := sc.Interpolate(args.Values[1])
	if err != nil {
		return err
	}
	id, err := sc.Interpolate(args.Values[2])
	if err != nil {
		return err
	}
	if err := s.next(ctx, false); err != nil {
		return err
	}
	if s.current.kind != kind || s.current.id != id {
		return diagnostic.Mark(diagnostic.Mismatch, fmt.Errorf("HTTP stream record %d: event type or ID mismatch", s.count))
	}
	return nil
}

func streamField(ctx context.Context, args stepport.Arguments) error {
	s, err := lookupStream(ctx, args, false)
	if err != nil {
		return err
	}
	if s.count == 0 {
		return diagnostic.Mark(diagnostic.Selection, errors.New("read an HTTP stream record first"))
	}
	path := args.Values[1]
	values, err := stepport.JSONPath(s.current.value, path)
	if err != nil {
		return fmt.Errorf("HTTP stream record %d: unsupported JSONPath", s.count)
	}
	if len(values) != 1 {
		return fmt.Errorf("HTTP stream record %d field %s: expected one match, got %d", s.count, path, len(values))
	}
	sc, _ := stepport.FromContext(ctx)
	want, err := sc.Render(args.Values[2])
	if err != nil {
		return err
	}
	if sc.Match(want, values[0], stepport.MatchOptions{Literal: true}) != nil {
		return fmt.Errorf("HTTP stream record %d field %s: value mismatch", s.count, path)
	}
	return nil
}

func streamEnd(ctx context.Context, args stepport.Arguments) error {
	s, err := lookupStream(ctx, args, false)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(args.Values[1])
	if err != nil || n != s.count {
		return fmt.Errorf("HTTP stream count mismatch: read %d records", s.count)
	}
	return s.next(ctx, true)
}
