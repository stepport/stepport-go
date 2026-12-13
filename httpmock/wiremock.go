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
	"regexp"
	"strings"
	"time"
)

const adminTimeout = 5 * time.Second

var errNoResponse = errors.New("WireMock did not respond")

var eventID = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)

type wireStub struct {
	base string
	id   string
}

func newWireStub(base string) wireStub {
	// Resource identity must remain unique even with deterministic scenario data.
	var id [16]byte
	rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return wireStub{
		base: strings.TrimRight(base, "/") + "/__admin/",
		id:   fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:]),
	}
}

func (s wireStub) create(ctx context.Context, method, path string, status int, body any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	response := map[string]any{"status": status}
	if body != nil {
		response["headers"] = map[string]string{"Content-Type": "application/json"}
		response["jsonBody"] = body
	}
	err := s.admin(ctx, http.MethodPost, "mappings", map[string]any{
		"id":       s.id,
		"request":  map[string]string{"method": method, "urlPath": path},
		"response": response,
	}, nil)
	// The server may have accepted the mapping before the connection failed.
	if errors.Is(err, errNoResponse) {
		return errors.Join(err, s.remove(context.WithoutCancel(ctx)))
	}
	return err
}

// Only accept IDs from events served by this mapping. Never delete by path.
func (s wireStub) calls(ctx context.Context) ([]string, error) {
	var journal struct {
		Requests []struct {
			ID          string
			StubMapping struct{ ID string }
		}
		RequestJournalDisabled bool
	}
	if err := s.admin(ctx, http.MethodGet, "requests?matchingStub="+s.id, nil, &journal); err != nil {
		return nil, err
	}
	if journal.RequestJournalDisabled || journal.Requests == nil {
		return nil, errors.New("WireMock request journal unavailable")
	}
	var calls []string
	for _, event := range journal.Requests {
		if event.StubMapping.ID != s.id || !eventID.MatchString(event.ID) {
			return nil, errors.New("WireMock returned an invalid or unrelated event")
		}
		calls = append(calls, event.ID)
	}
	return calls, nil
}

func (s wireStub) remove(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	// Stop serving before reading the journal to include calls after assertions.
	err := s.admin(ctx, http.MethodDelete, "mappings/"+s.id, nil, nil)
	calls, readErr := s.calls(ctx)
	err = errors.Join(err, readErr)
	for _, id := range calls {
		err = errors.Join(err, s.admin(ctx, http.MethodDelete, "requests/"+id, nil, nil))
	}
	return err
}

func (s wireStub) admin(ctx context.Context, method, path string, body, target any) error {
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return errors.New("invalid WireMock mapping JSON")
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, s.base+path, bytes.NewReader(data))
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
				return fmt.Errorf("%s %s: %w: %w", method, path, errNoResponse, cause)
			}
		}
		return fmt.Errorf("%s %s: %w", method, path, errNoResponse)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("WireMock %s %s: status %d", method, path, resp.StatusCode)
	}
	if target != nil {
		const maxSize = 4 << 20
		reply, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
		if err != nil || len(reply) > maxSize || json.Unmarshal(reply, target) != nil {
			return errors.New("invalid or oversized WireMock journal")
		}
	}
	return nil
}
