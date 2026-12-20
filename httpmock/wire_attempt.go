package httpmock

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"strconv"

	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

// Keep the request even when the provider cannot establish a reply or its
// timing. Dropping an event would change the ordinal of later attempts.
func (s wireStub) attempt(e wireEvent) (recordedAttempt, error) {
	var a recordedAttempt
	mapping := e.StubMapping.ID
	index := slices.Index(s.ids, mapping)
	if e.WasMatched == nil || !*e.WasMatched || index < 0 {
		return a, errors.New("unrelated WireMock attempt")
	}
	req, err := e.recorded()
	if err != nil {
		return a, err
	}
	a.request = req
	a.position = s.sequencePosition(e, index)
	if a.position != 0 {
		a.length = len(s.ids)
	}
	a.readWireMeasurements(e)
	// WireMock 3.13.2-3 can record totalTime=0 before writing the first
	// chunk. Retain the request but never infer completion or call order
	// from such an interval, even when a full configured body is logged.
	if s.dribbled[mapping] {
		a.timed = false
	}
	size, known := s.sizes[mapping]
	a.responseErr = a.readWireResponse(e.Response, size, known)
	return a, nil
}

// Mappings are installed in reverse. Their IDs alone do not prove which
// state the journal recorded, and the last state can serve multiple calls.
func (s wireStub) sequencePosition(e wireEvent, index int) int {
	m := e.StubMapping
	if len(s.ids) < 2 || s.scenario == "" || m.ScenarioName != s.scenario {
		return 0
	}
	position := len(s.ids) - index
	required, next := "Started", ""
	if position > 1 {
		required = strconv.Itoa(position - 1)
	}
	if position < len(s.ids) {
		next = strconv.Itoa(position)
	}
	if m.RequiredScenarioState != required || m.NewScenarioState != next {
		return 0
	}
	return position
}

func (a *recordedAttempt) readWireMeasurements(e wireEvent) {
	// Strict decoding rejects duplicate evidence. An explicit empty Base64
	// string is a valid capture. The text fallback used for fixture matching
	// cannot establish byte counts, and gzip can change the declared length.
	value, err := fixture.Decode(e.Request)
	request, ok := value.(map[string]any)
	if err != nil || !ok {
		return
	}
	encoded, present := request["bodyAsBase64"].(string)
	a.requestBytesKnown = present && encoded == base64.StdEncoding.EncodeToString(a.request.Body)

	value, err = fixture.Decode(e.Timing)
	timing, ok := value.(map[string]any)
	if err != nil || !ok {
		return
	}
	date, _ := request["loggedDate"].(json.Number)
	total, _ := timing["totalTime"].(json.Number)
	start, startErr := date.Int64()
	elapsed, elapsedErr := total.Int64()
	if startErr != nil || elapsedErr != nil || start < 0 || elapsed < 0 || elapsed > math.MaxInt64-start {
		return
	}
	a.start, a.end, a.timed = start, start+elapsed, true
}

func (a *recordedAttempt) readWireResponse(raw json.RawMessage, size int, known bool) error {
	// Decode only the recorded response. A definition describes intent and
	// must never supply a missing status, header, body or fault.
	value, err := fixture.Decode(raw)
	response, ok := value.(map[string]any)
	if err != nil || !ok {
		return errors.New("recorded response unavailable")
	}
	if fault, present := response["fault"]; present {
		// WireMock can log a synthetic 200 for a connection failure.
		switch fault {
		case "CONNECTION_RESET_BY_PEER":
			a.fault = "connectionReset"
		case "EMPTY_RESPONSE":
			a.fault = "emptyResponse"
		default:
			return errors.New("recorded response fault unavailable or unsupported")
		}
		return nil
	}
	// Even a delayed response still in flight may already have a body in
	// the journal. Require a completed interval before using its fields.
	if !a.timed {
		return errors.New("recorded response completion unavailable")
	}
	number, _ := response["status"].(json.Number)
	status, err := number.Int64()
	if err != nil || status < 100 || status > 599 {
		return errors.New("recorded response status unavailable")
	}
	a.status = int(status)
	a.headers = recordedHeaders(response["headers"])
	a.body, a.bodyErr = recordedBody(response, size, known)
	return nil
}

func recordedHeaders(raw any) http.Header {
	fields, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	headers := make(http.Header, len(fields))
	for name, field := range fields {
		values, multiple := field.([]any)
		if !multiple {
			values = []any{field}
		}
		if !httpconfig.Token(name) || len(values) == 0 {
			return nil
		}
		for _, item := range values {
			value, ok := item.(string)
			if !ok || !httpconfig.HeaderValue(value) {
				return nil
			}
			headers.Add(name, value)
		}
	}
	return headers
}

func recordedBody(response map[string]any, size int, known bool) ([]byte, error) {
	const limit = 1 << 20
	oversized := errors.New("recorded response body exceeds 1 MiB")
	var body []byte
	if raw, present := response["bodyAsBase64"]; present {
		encoded, ok := raw.(string)
		if !ok {
			return nil, errors.New("invalid recorded response body")
		}
		if len(encoded) > base64.StdEncoding.EncodedLen(limit) {
			return nil, oversized
		}
		data, err := base64.StdEncoding.Strict().DecodeString(encoded)
		if err != nil {
			return nil, errors.New("invalid recorded response body")
		}
		body = data
	} else if text, ok := response["body"].(string); ok {
		if len(text) > limit {
			return nil, oversized
		}
		body = []byte(text)
	} else {
		return nil, errors.New("recorded response body unavailable")
	}
	// WireMock may truncate the journal without a flag. Use the static
	// reply's byte count only to reject incomplete or inconsistent evidence.
	switch {
	case len(body) > limit:
		return nil, oversized
	case !known || size < 0:
		return nil, errors.New("recorded response body size unavailable")
	case len(body) < size:
		return nil, errors.New("truncated recorded response body")
	case len(body) > size:
		return nil, errors.New("recorded response body size mismatch")
	}
	return body, nil
}
