package httpclient

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/stepport/stepport-go/internal/fixture"
)

type record struct {
	kind, id string
	value    any
}

type recordReader struct {
	buf       *bufio.Reader
	limits    streamLimits
	remaining int
	lastID    string
	skipLF    bool
}

func newRecordReader(body io.Reader, limits streamLimits) *recordReader {
	return &recordReader{
		buf:    bufio.NewReader(io.LimitReader(body, int64(limits.bytes)+1)),
		limits: limits, remaining: limits.bytes,
	}
}

// Return a line only after its delimiter, except for the last NDJSON
// record. In SSE a bare CR ends a line immediately. Waiting for a possible
// LF would deadlock a peer that pauses just after that CR.
func (r *recordReader) line(budget *int) (string, error) {
	var data strings.Builder
	sse := r.limits.format == "sse"
	first := r.remaining == r.limits.bytes
	for {
		b, err := r.buf.ReadByte()
		if err == io.EOF {
			if sse || data.Len() == 0 {
				return "", io.EOF
			}
			break
		}
		if err != nil {
			return "", errors.New("interrupted stream")
		}
		r.remaining--
		if r.remaining < 0 {
			return "", errors.New("stream byte limit exceeded")
		}
		if r.skipLF {
			r.skipLF = false
			if b == '\n' {
				continue
			}
		}
		if b == '\n' || (sse && b == '\r') {
			r.skipLF = b == '\r'
			break
		}
		if !sse && b == '\r' {
			next, err := r.buf.ReadByte()
			if err != nil && err != io.EOF {
				return "", errors.New("interrupted stream")
			}
			if next != '\n' {
				return "", errors.New("invalid NDJSON delimiter")
			}
			r.remaining--
			if r.remaining < 0 {
				return "", errors.New("stream byte limit exceeded")
			}
			break
		}
		*budget--
		if *budget < 0 {
			return "", errors.New("record byte limit exceeded")
		}
		data.WriteByte(b)
	}
	line := data.String()
	if !utf8.ValidString(line) {
		return "", errors.New("invalid UTF-8")
	}
	if sse && first {
		line = strings.TrimPrefix(line, "\uFEFF")
	}
	return line, nil
}

func (r *recordReader) next() (record, error) {
	budget := r.limits.recordBytes
	var event record
	var data strings.Builder
	for {
		line, err := r.line(&budget)
		if err != nil {
			return record{}, err
		}
		if r.limits.format == "ndjson" {
			if line == "" {
				continue
			}
			return decodeRecord(record{}, line)
		}
		if line == "" {
			if data.Len() == 0 {
				// Comment-only heartbeats do not dispatch an event.
				event.kind = ""
				budget = r.limits.recordBytes
				continue
			}
			if event.kind == "" {
				event.kind = "message"
			}
			event.id = r.lastID
			return decodeRecord(event, strings.TrimSuffix(data.String(), "\n"))
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			event.kind = value
		case "id":
			if !strings.ContainsRune(value, '\x00') {
				r.lastID = value
			}
		case "data":
			data.WriteString(value)
			data.WriteByte('\n')
		}
	}
}

func decodeRecord(event record, data string) (record, error) {
	value, err := fixture.Decode([]byte(data))
	if err != nil {
		return record{}, errors.New("invalid record JSON")
	}
	event.value = value
	return event, nil
}
