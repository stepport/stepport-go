package httpclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

func (c client) registerConcurrency(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpclient.concurrent", Pattern: "I send concurrent HTTP requests",
		Usage:   "Send two to eight named requests from one JSON or YAML list and wait for every worker.",
		Example: "I send concurrent HTTP requests",
	}, c.sendConcurrent)
	r.Step(stepport.Step{
		ID: "httpclient.concurrentStatuses", Pattern: "the concurrent HTTP responses should have statuses {string}",
		Usage:   "Check every status in the latest group, including duplicates, in any order.",
		Example: `the concurrent HTTP responses should have statuses "200,412"`,
	}, concurrentStatuses)
	r.Step(stepport.Step{
		ID: "httpclient.concurrentSelect", Pattern: "I select the concurrent HTTP response with status {int}",
		Usage:   "Select the only response in the latest group with this status.",
		Example: `I select the concurrent HTTP response with status 200`,
	}, selectConcurrent)
}

type groupRequest struct {
	name   string
	target target
	req    *http.Request
}

func (c client) sendConcurrent(ctx context.Context, args stepport.Arguments) error {
	s := ctx.Value(stateKey{}).(*state)
	s.concurrent, s.last, s.attempt = nil, response{}, nil
	if s.requestName != "" || len(s.pending.headers) != 0 || len(s.pending.query) != 0 {
		return errors.New("concurrent requests require no pending name or request options")
	}
	if args.DocString == nil || args.Table != nil {
		return errors.New("expected a JSON or YAML list of concurrent HTTP requests")
	}
	doc, err := fixture.Document(args.DocString.MediaType, []byte(args.DocString.Content))
	entries, ok := doc.([]any)
	if err != nil || !ok || len(entries) < 2 || len(entries) > 8 {
		return errors.New("expected a JSON or YAML list of 2 to 8 concurrent HTTP requests")
	}

	// Resolve all placeholders on the scenario thread, in declaration order.
	// Even a bad final row must prevent every request from reaching the wire.
	sc, _ := stepport.FromContext(ctx)
	group := make([]groupRequest, len(entries))
	seen := map[string]bool{}
	for i, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		item, err := c.prepareGroupRequest(ctx, sc, entry)
		if err != nil {
			return fmt.Errorf("concurrent HTTP request %d: %w", i+1, err)
		}
		if _, used := s.named[item.name]; used || seen[item.name] {
			return fmt.Errorf("concurrent HTTP request %d: duplicate request name", i+1)
		}
		seen[item.name] = true
		group[i] = item
	}
	results, err := runGroup(ctx, group)
	if err != nil {
		return err
	}
	for i, item := range group {
		s.record(item.name, item.target.method, item.target.endpoint, results[i])
		s.concurrent = append(s.concurrent, item.name)
	}
	return nil
}

func (c client) prepareGroupRequest(ctx context.Context, sc *stepport.Scenario, entry any) (groupRequest, error) {
	var item groupRequest
	row, _ := entry.(map[string]any)
	for key := range row {
		switch key {
		case "name", "target", "headers", "timeout", "file", "json":
		default:
			return item, errors.New("unknown request option")
		}
	}
	item.name, _ = row["name"].(string)
	targetName, _ := row["target"].(string)
	if !httpconfig.Token(item.name) || len(item.name) > 64 || strings.Contains(item.name, "${") || targetName == "" {
		return item, errors.New("expected a literal name and a target")
	}
	t, err := c.target(sc, targetName)
	if err != nil {
		return item, errors.New("invalid request target")
	}
	timeout := 30 * time.Second
	if value, present := row["timeout"]; present {
		raw, _ := value.(string)
		timeout, err = time.ParseDuration(raw)
		if err != nil || timeout <= 0 || timeout > 30*time.Second {
			return item, errors.New("expected a positive timeout up to 30s")
		}
	}
	t.timeout = min(t.timeout, timeout)
	item.target = t
	var options requestOptions
	if value, present := row["headers"]; present {
		headers, ok := value.(map[string]any)
		if !ok {
			return item, errors.New("expected a headers object")
		}
		for _, key := range slices.Sorted(maps.Keys(headers)) {
			raw, ok := headers[key].(string)
			if !ok {
				return item, errors.New("expected a string header value")
			}
			value, err := sc.Interpolate(raw)
			if err != nil || options.header(key, value) != nil {
				return item, errors.New("invalid request header")
			}
		}
	}
	body, media, err := groupBody(sc, row)
	if err != nil {
		return item, err
	}
	item.req, err = c.newRequest(ctx, sc, t, options, body, media)
	if err != nil {
		return item, errors.New("invalid request options")
	}
	return item, nil
}

func groupBody(sc *stepport.Scenario, row map[string]any) (io.Reader, string, error) {
	source, file := row["file"]
	value, inline := row["json"]
	format := "json"
	switch {
	case file && inline:
		return nil, "", errors.New("choose file or json")
	case file:
		path, ok := source.(string)
		if !ok || strings.Contains(path, "${") {
			return nil, "", errors.New("expected a literal fixture path")
		}
		resource, err := sc.Load(path)
		if err != nil {
			return nil, "", errors.New("cannot load request fixture")
		}
		format, value = resource.Format, resource.Value
	case inline:
		rendered, err := sc.Render(value)
		if err != nil {
			return nil, "", errors.New("invalid JSON body")
		}
		value = rendered
	default:
		return nil, "", nil
	}
	data, media, err := httpconfig.EncodeBody(format, value)
	if err != nil || len(data) > 1<<20 {
		return nil, "", errors.New("expected a request body within 1 MiB")
	}
	return bytes.NewReader(data), media, nil
}

// All round trips must be in progress before any can reach the network.
// This barrier proves client overlap without claiming server-side ordering.
type groupTransport struct {
	transport http.RoundTripper
	remaining atomic.Int32
	ready     chan struct{}
}

func (g *groupTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if g.remaining.Add(-1) == 0 {
		close(g.ready)
	}
	select {
	case <-r.Context().Done():
		// No downstream transport has taken ownership of the body yet.
		if r.Body != nil {
			_ = r.Body.Close()
		}
		return nil, r.Context().Err()
	case <-g.ready:
		return g.transport.RoundTrip(r)
	}
}

func runGroup(parent context.Context, group []groupRequest) ([]response, error) {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("concurrent HTTP requests require the standard transport")
	}
	// Each member gets one fresh connection. A stale keep-alive, a refused
	// HTTP/2 stream or a redirect could otherwise replay a payment.
	tr := base.Clone()
	tr.Protocols = new(http.Protocols)
	tr.Protocols.SetHTTP1(true)
	tr.DisableKeepAlives = true
	defer tr.CloseIdleConnections()
	return exchangeGroup(parent, group, tr)
}

func exchangeGroup(parent context.Context, group []groupRequest, tr http.RoundTripper) ([]response, error) {
	gate := &groupTransport{transport: tr, ready: make(chan struct{})}
	gate.remaining.Store(int32(len(group)))
	client := http.Client{Transport: gate, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	results := make([]response, len(group))
	failures := make([]error, len(group))
	var wg sync.WaitGroup
	for i, item := range group {
		wg.Go(func() {
			member, stop := context.WithTimeout(ctx, item.target.timeout)
			defer stop()
			results[i], failures[i] = exchange(&client, item.req.WithContext(member), "concurrent request", nil)
			if failures[i] == nil {
				failures[i] = member.Err()
			}
			if failures[i] != nil {
				cancel()
			}
		})
	}
	wg.Wait()
	if err := parent.Err(); err != nil {
		return nil, err
	}
	for i, err := range failures {
		if err != nil && !errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("concurrent HTTP request %d: %w", i+1, err)
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return results, nil
}

func concurrentStatuses(ctx context.Context, args stepport.Arguments) error {
	s := ctx.Value(stateKey{}).(*state)
	if len(s.concurrent) == 0 {
		return diagnostic.Mark(diagnostic.Selection, errors.New("no completed concurrent HTTP group"))
	}
	if args.Table != nil || args.DocString != nil {
		return errors.New("unexpected argument for concurrent status check")
	}
	var want, got []int
	for raw := range strings.SplitSeq(args.Values[0], ",") {
		value := strings.TrimSpace(raw)
		status, err := strconv.Atoi(value)
		if err != nil || len(value) != 3 || status < 100 || status > 599 {
			return errors.New("expected comma-separated HTTP statuses")
		}
		want = append(want, status)
	}
	for _, name := range s.concurrent {
		got = append(got, s.named[name].status)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(want, got) {
		return fmt.Errorf("expected concurrent statuses %v, got %v", want, got)
	}
	return nil
}

func selectConcurrent(ctx context.Context, args stepport.Arguments) error {
	s := ctx.Value(stateKey{}).(*state)
	if args.Table != nil || args.DocString != nil {
		return errors.New("unexpected argument for concurrent selection")
	}
	want, err := strconv.Atoi(args.Values[0])
	if err != nil || want < 100 || want > 599 {
		return errors.New("expected an HTTP status between 100 and 599")
	}
	var matches []string
	for _, name := range s.concurrent {
		if s.named[name].status == want {
			matches = append(matches, name)
		}
	}
	if len(matches) != 1 {
		return diagnostic.Mark(diagnostic.Selection, fmt.Errorf("expected one concurrent response with status %d, got %d", want, len(matches)))
	}
	return selectResponse(ctx, stepport.Arguments{Values: matches})
}
