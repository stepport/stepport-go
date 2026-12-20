package httpmock

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/stepport/stepport-go/internal/diagnostic"
)

const adminTimeout = 5 * time.Second

var errNoResponse = errors.New("WireMock did not respond")

var eventID = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)

type wiremock string

type wireStub struct {
	server   wiremock
	ids      []string
	scenario string
	sizes    map[string]int
	dribbled map[string]bool
}

func (w wiremock) instance() string {
	// Configured base URLs were validated at registration. Aliases for the
	// same admin endpoint must not start a second observation.
	u, _ := url.Parse(string(w))
	host := strings.ToLower(u.Host)
	if u.Scheme == "https" {
		host = strings.TrimSuffix(host, ":443")
	} else {
		host = strings.TrimSuffix(host, ":80")
	}
	return u.Scheme + "://" + host + strings.TrimRight(u.EscapedPath(), "/")
}

func (w wiremock) mappingIDs(a activation) []string {
	s, ok := a.(wireStub)
	if !ok || s.server.instance() != w.instance() {
		return nil
	}
	return s.ids
}

func wireID() string {
	// Resource identity must remain unique even with deterministic scenario data.
	var id [16]byte
	rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}

func wireRequest(r route) (map[string]any, error) {
	req := map[string]any{"method": r.Method, "urlPath": r.Path}
	for field, values := range map[string]map[string]string{
		"headers": r.Headers, "queryParameters": r.Query, "cookies": r.Cookies,
	} {
		if len(values) == 0 {
			continue
		}
		matchers := make(map[string]map[string]string, len(values))
		for key, value := range values {
			matchers[key] = map[string]string{"equalTo": value}
		}
		req[field] = matchers
	}
	if r.JSON != nil {
		data, err := json.Marshal(r.JSON)
		if err != nil {
			return nil, errors.New("invalid JSON request pattern")
		}
		req["bodyPatterns"] = []map[string]string{{"equalToJson": string(data)}}
	} else if r.BodyText != nil {
		req["bodyPatterns"] = []map[string]string{{"equalTo": *r.BodyText}}
	}
	return req, nil
}

func wireResponse(r reply) map[string]any {
	resp := map[string]any{}
	if r.Delay > 0 {
		resp["fixedDelayMilliseconds"] = r.Delay.Milliseconds()
	}
	if d := r.Dribble; d != nil {
		resp["chunkedDribbleDelay"] = map[string]any{"numberOfChunks": d.Chunks, "totalDuration": d.Duration.Milliseconds()}
	}
	switch r.Fault {
	case "connectionReset":
		resp["fault"] = "CONNECTION_RESET_BY_PEER"
	case "emptyResponse":
		resp["fault"] = "EMPTY_RESPONSE"
	default:
		resp["status"] = r.Status
		if len(r.Headers) > 0 {
			resp["headers"] = r.Headers
		}
		if r.Body != nil {
			// Avoid re-encoding JSON numbers through WireMock's jsonBody.
			resp["body"] = *r.Body
		}
	}
	return resp
}

func (w wiremock) enable(ctx context.Context, r route, responses []reply) (activation, error) {
	request, err := wireRequest(r)
	if err != nil {
		return nil, err
	}
	stub := wireStub{server: w, sizes: make(map[string]int)}
	if len(responses) > 1 {
		stub.scenario = wireID()
	}
	// Install the starting state last. No call can advance a sequence
	// before its next response exists. The final state never advances.
	for i, response := range slices.Backward(responses) {
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, stub.remove(context.WithoutCancel(ctx)))
		}
		id := wireID()
		// A provider may silently shorten the logged body. Retain only the
		// byte count of each static reply, never use it as observed content.
		if response.Dribble != nil {
			if stub.dribbled == nil {
				stub.dribbled = make(map[string]bool)
			}
			stub.dribbled[id] = true
		}
		stub.sizes[id] = 0
		if response.Body != nil {
			stub.sizes[id] = len(*response.Body)
		}
		mapping := map[string]any{"id": id, "request": request, "response": wireResponse(response)}
		if len(responses) > 1 {
			state := "Started"
			if i > 0 {
				state = strconv.Itoa(i)
			}
			mapping["scenarioName"] = stub.scenario
			mapping["requiredScenarioState"] = state
			if i < len(responses)-1 {
				mapping["newScenarioState"] = strconv.Itoa(i + 1)
			}
		}
		err := w.admin(ctx, http.MethodPost, "mappings", mapping, nil)
		// A lost reply can mean the mapping was accepted. Never delete
		// an explicitly rejected ID, e.g. an existing mapping on conflict.
		if err == nil || errors.Is(err, errNoResponse) {
			stub.ids = append(stub.ids, id)
		}
		if err != nil {
			return nil, errors.Join(err, stub.remove(context.WithoutCancel(ctx)))
		}
	}
	return stub, nil
}

type wireEvent struct {
	ID          string
	WasMatched  *bool
	StubMapping struct {
		ID, ScenarioName, RequiredScenarioState, NewScenarioState string
	}
	Request, Response, Timing json.RawMessage
}

type wireJournal struct {
	Requests               []wireEvent
	Meta                   struct{ Total *int }
	RequestJournalDisabled *bool
}

// A provider observation needs a complete, unfiltered journal. Retain only
// event identities and match evidence, never request or response payloads.
func (w wiremock) snapshot(ctx context.Context) (snapshot, error) {
	events, err := w.fullJournal(ctx)
	if err != nil {
		return nil, err
	}
	result := make(snapshot, len(events))
	for _, e := range events {
		result[e.ID] = e.StubMapping.ID
	}
	return result, nil
}

func (w wiremock) fullJournal(ctx context.Context) ([]wireEvent, error) {
	var journal wireJournal
	if err := w.admin(ctx, http.MethodGet, "requests", nil, &journal); err != nil {
		return nil, err
	}
	if journal.RequestJournalDisabled == nil || *journal.RequestJournalDisabled {
		return nil, diagnostic.Mark(diagnostic.Unavailable, errors.New("WireMock request journal disabled or unknown"))
	}
	if journal.Requests == nil || journal.Meta.Total == nil || *journal.Meta.Total != len(journal.Requests) {
		return nil, errors.New("incomplete WireMock request journal")
	}
	seen := make(map[string]bool, len(journal.Requests))
	for i := range journal.Requests {
		e := &journal.Requests[i]
		id := strings.ToLower(e.ID)
		if seen[id] || !eventID.MatchString(id) || e.WasMatched == nil {
			return nil, errors.New("invalid or duplicate WireMock event")
		}
		seen[id] = true
		e.ID = id
		// WireMock may assign a synthetic stub ID to an unmatched 404.
		var mapping string
		if *e.WasMatched {
			mapping = strings.ToLower(e.StubMapping.ID)
			if !eventID.MatchString(mapping) {
				return nil, errors.New("invalid WireMock mapping identity")
			}
		}
		e.StubMapping.ID = mapping
	}
	return journal.Requests, ctx.Err()
}

// A single journal read gives both mocks the same observation boundary,
// even when each of them spans multiple mappings.
func (s wireStub) attempts(ctx context.Context, other activation) ([]recordedAttempt, []recordedAttempt, error) {
	second, ok := other.(wireStub)
	if other != nil && (!ok || s.server.instance() != second.server.instance()) {
		return nil, nil, errors.New("call order requires one shared provider journal")
	}
	events, err := s.server.fullJournal(ctx)
	if err != nil {
		return nil, nil, diagnostic.Mark(diagnostic.Unavailable, fmt.Errorf("journal unavailable: %w", err))
	}
	var left, right []recordedAttempt
	for _, e := range events {
		var owner wireStub
		var group *[]recordedAttempt
		switch {
		case slices.Contains(s.ids, e.StubMapping.ID):
			owner, group = s, &left
		case slices.Contains(second.ids, e.StubMapping.ID):
			owner, group = second, &right
		default:
			continue
		}
		a, err := owner.attempt(e)
		if err != nil {
			return nil, nil, err
		}
		*group = append(*group, a)
	}
	return left, right, ctx.Err()
}

// Validate ownership before using any event ID, even during cleanup.
func (w wiremock) events(ctx context.Context, id string) ([]wireEvent, error) {
	var journal wireJournal
	if err := w.admin(ctx, http.MethodGet, "requests?matchingStub="+id, nil, &journal); err != nil {
		return nil, err
	}
	incomplete := journal.Meta.Total != nil && *journal.Meta.Total != len(journal.Requests)
	if (journal.RequestJournalDisabled != nil && *journal.RequestJournalDisabled) || journal.Requests == nil || incomplete {
		return nil, diagnostic.Mark(diagnostic.Unavailable, errors.New("WireMock request journal unavailable or incomplete"))
	}
	seen := make(map[string]bool, len(journal.Requests))
	for _, event := range journal.Requests {
		key := strings.ToLower(event.ID)
		if event.StubMapping.ID != id || (event.WasMatched != nil && !*event.WasMatched) || !eventID.MatchString(key) || seen[key] {
			return nil, errors.New("WireMock returned an invalid or unrelated event")
		}
		seen[key] = true
	}
	return journal.Requests, nil
}

func (s wireStub) calls(ctx context.Context) ([]recordedRequest, error) {
	var calls []recordedRequest
	seen := make(map[string]bool)
	for _, id := range s.ids {
		events, err := s.server.events(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, e := range events {
			call, err := e.recorded()
			if err != nil {
				return nil, err
			}
			if seen[call.ID] {
				return nil, errors.New("WireMock returned the same event for multiple mappings")
			}
			seen[call.ID] = true
			calls = append(calls, call)
		}
	}
	return calls, nil
}

func (e wireEvent) recorded() (recordedRequest, error) {
	call := recordedRequest{ID: strings.ToLower(e.ID)}
	// An ID-only event still contributes to a count.
	if e.Request == nil {
		return call, nil
	}
	var r struct {
		Method, URL, Body string
		BodyAsBase64      []byte
		Headers           map[string]json.RawMessage
	}
	invalid := errors.New("invalid recorded WireMock request")
	if json.Unmarshal(e.Request, &r) != nil || r.Method == "" {
		return call, invalid
	}
	u, err := url.ParseRequestURI(r.URL)
	if err != nil {
		return call, invalid
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return call, invalid
	}
	var headers http.Header
	if r.Headers != nil {
		headers = make(http.Header, len(r.Headers))
	}
	for name, raw := range r.Headers {
		// WireMock uses a string for one value, an array for several.
		var values []string
		if raw[0] == '"' {
			var value string
			if json.Unmarshal(raw, &value) != nil {
				return call, invalid
			}
			values = []string{value}
		} else if json.Unmarshal(raw, &values) != nil || len(values) == 0 {
			return call, invalid
		}
		for _, value := range values {
			headers.Add(name, value)
		}
	}
	body := r.BodyAsBase64
	if body == nil {
		body = []byte(r.Body)
	}
	return recordedRequest{ID: call.ID, Method: r.Method, Path: u.EscapedPath(), Query: query, Headers: headers, Body: body}, nil
}

func (s wireStub) remove(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	// Stop serving before reading the journal to include calls after assertions.
	// WireMock drops a scenario when its last mapping is removed.
	var err error
	for _, id := range slices.Backward(s.ids) {
		err = errors.Join(err, s.server.admin(ctx, http.MethodDelete, "mappings/"+id, nil, nil))
	}
	for _, id := range s.ids {
		events, readErr := s.server.events(ctx, id)
		err = errors.Join(err, readErr)
		for _, event := range events {
			err = errors.Join(err, s.server.admin(ctx, http.MethodDelete, "requests/"+event.ID, nil, nil))
		}
	}
	return err
}

func lostConnection(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EPIPE)
}

func (w wiremock) admin(ctx context.Context, method, path string, body, target any) error {
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return errors.New("invalid WireMock mapping JSON")
		}
	}
	endpoint := strings.TrimRight(string(w), "/") + "/__admin/" + path
	// The query and path suffix can contain mapping or journal IDs.
	resource, _, _ := strings.Cut(path, "?")
	resource, _, _ = strings.Cut(resource, "/")
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(data))
	if err != nil {
		return errors.New("invalid WireMock request")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{
		Timeout:       adminTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		// Do not log raw transport errors, which can contain sensitive URLs.
		for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
			if errors.Is(err, cause) {
				return diagnostic.Mark(diagnostic.Transport, fmt.Errorf("%s %s: %w: %w", method, resource, errNoResponse, cause))
			}
		}
		if method == http.MethodGet && lostConnection(err) {
			return diagnostic.Mark(diagnostic.Transport, fmt.Errorf("%w: %w", errTransientJournal, errNoResponse))
		}
		return diagnostic.Mark(diagnostic.Transport, fmt.Errorf("%s %s: %w", method, resource, errNoResponse))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if method == http.MethodGet {
			switch resp.StatusCode {
			case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
				return fmt.Errorf("%w: WireMock status %d", errTransientJournal, resp.StatusCode)
			}
		}
		return fmt.Errorf("WireMock %s %s: status %d", method, resource, resp.StatusCode)
	}
	if target != nil {
		const maxSize = 4 << 20
		reply, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if method == http.MethodGet && lostConnection(err) {
			return fmt.Errorf("%w: interrupted WireMock response", errTransientJournal)
		}
		if err != nil || len(reply) > maxSize || json.Unmarshal(reply, target) != nil {
			return errors.New("invalid or oversized WireMock journal")
		}
	}
	return nil
}
