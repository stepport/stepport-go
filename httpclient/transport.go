package httpclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

const maxResponseBytes = 1 << 20

type target struct {
	method, address, endpoint string
	timeout                   time.Duration
	follow                    bool
}

func (c client) target(sc *stepport.Scenario, name string) (target, error) {
	t := target{timeout: c.cfg.Timeout, follow: c.cfg.FollowRedirects}
	base := strings.TrimRight(c.cfg.BaseURL, "/")
	if ep, ok := c.cfg.Endpoints[name]; ok {
		t.method, t.endpoint = ep.Method, name
		if ep.FollowRedirects != nil {
			t.follow = *ep.FollowRedirects
		}
		if ep.Timeout > 0 {
			t.timeout = ep.Timeout
		}
		path, err := httpconfig.RequestPath(sc.Interpolate, ep.Path)
		if err != nil {
			return t, fmt.Errorf("endpoints.%s.path: %w", name, err)
		}
		t.address = base + path
		return t, nil
	}

	// Keep one grammar for all three body forms. A direct target includes
	// its method. Never use the resolved address in errors or history.
	method, raw, ok := strings.Cut(name, " ")
	if !ok {
		return t, diagnostic.Mark(diagnostic.Reference, errors.New("unknown HTTP endpoint"))
	}
	if method == "" || raw == "" || strings.ContainsAny(raw, " \t\r\n#") {
		return t, errors.New("expected an HTTP method and URL")
	}
	t.method = method
	address, err := directAddress(sc, base, raw)
	t.address = address
	return t, err
}

func directAddress(sc *stepport.Scenario, base, raw string) (string, error) {
	path, query, hasQuery := strings.Cut(raw, "?")
	if strings.Contains(query, "${") {
		return "", errors.New("use the HTTP request query table for dynamic values")
	}
	if !strings.HasPrefix(path, "/") {
		// Split an absolute URL or a base placeholder before interpolation.
		// A value inserted into a path must never become part of the origin.
		start := 0
		if i := strings.Index(path, "://"); i >= 0 {
			start = i + 3
		}
		end := len(path)
		if i := strings.IndexByte(path[start:], '/'); i >= 0 {
			end = start + i
		}
		origin, err := sc.Interpolate(path[:end])
		if err != nil {
			return "", err
		}
		if !httpconfig.BaseURL(origin) {
			return "", errors.New("invalid HTTP(S) target or method")
		}
		base, path = strings.TrimRight(origin, "/"), path[end:]
	} else if base == "" {
		return "", errors.New("a relative HTTP target requires baseURL")
	}
	if path != "" {
		resolved, err := httpconfig.RequestPath(sc.Interpolate, path)
		if err != nil {
			return "", err
		}
		base += resolved
	}
	if hasQuery {
		base += "?" + query
	}
	return base, nil
}

func sameOrigin(a, b *url.URL) bool {
	return a.Scheme == b.Scheme && a.Host == b.Host
}

func (t target) redirect(next *http.Request, via []*http.Request) error {
	// A different port, host or scheme could receive headers, cookies and
	// replayable request bodies. Return the redirect for inspection instead.
	if !t.follow || next.URL.User != nil || !sameOrigin(via[0].URL, next.URL) {
		return http.ErrUseLastResponse
	}
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	return nil
}

type sendMode int

const (
	withoutBody sendMode = iota
	withBody
	attemptWithTimeout
	cancelAfterPrefix
	multipartForm
	urlForm
)

func (c client) sendEmpty(ctx context.Context, args stepport.Arguments) error {
	return c.execute(ctx, args, withoutBody)
}

func (c client) send(ctx context.Context, args stepport.Arguments) error {
	return c.execute(ctx, args, withBody)
}

func (c client) execute(ctx context.Context, args stepport.Arguments, mode sendMode) error {
	s := ctx.Value(stateKey{}).(*state)
	options, name := s.pending, s.requestName
	s.pending, s.requestName, s.last, s.attempt = requestOptions{}, "", response{}, nil
	sc, _ := stepport.FromContext(ctx)
	t, err := c.target(sc, args.Values[0])
	if err != nil {
		return err
	}
	var body io.Reader
	var mediaType string
	switch mode {
	case withBody:
		data, contentType, err := requestBody(sc, args)
		if err != nil {
			return err
		}
		body, mediaType = bytes.NewReader(data), contentType
	case multipartForm, urlForm:
		payload, err := c.formBody(ctx, args, mode)
		if err != nil {
			return err
		}
		defer payload.close()
		body, mediaType = payload.body, payload.mediaType
		// An explicit override would invalidate the generated boundary.
		// Suppress any configured default before its template is evaluated.
		if err := options.header("Content-Type", mediaType); err != nil {
			return errors.New("the form encoder sets Content-Type")
		}
	default:
		if args.DocString != nil || args.Table != nil {
			return errors.New("unexpected argument for a bodyless HTTP request")
		}
	}
	req, err := c.newRequest(ctx, sc, t, options, body, mediaType)
	if err != nil {
		return err
	}
	trial, err := t.prepareAttempt(mode, args)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: t.timeout, CheckRedirect: t.redirect}
	// Use a fresh connection for explicit attempts. The standard transport
	// can silently retry a GET on a broken reused connection. Also prevent
	// automatic gzip negotiation when Accept-Encoding was explicitly removed.
	noGzip := slices.Contains(options.removed, "Accept-Encoding")
	if trial != nil || noGzip {
		base, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			if trial == nil {
				return errors.New("removing Accept-Encoding requires the standard HTTP transport")
			}
			return errors.New("an HTTP attempt requires the standard HTTP transport")
		}
		tr := base.Clone()
		tr.DisableCompression = tr.DisableCompression || noGzip
		tr.DisableKeepAlives = tr.DisableKeepAlives || trial != nil
		defer tr.CloseIdleConnections()
		client.Transport = tr
	}
	label := t.endpoint
	if label == "" {
		label = "direct request"
	}
	result, err := exchange(&client, req, label, trial)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.attempt = trial
	if result.status != 0 {
		s.record(name, t.method, t.endpoint, result)
	}
	return nil
}

func (c client) newRequest(ctx context.Context, sc *stepport.Scenario, t target, options requestOptions, body io.Reader, mediaType string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, t.method, t.address, body)
	if err != nil || req.URL.Hostname() == "" || req.URL.User != nil ||
		(req.URL.Scheme != "http" && req.URL.Scheme != "https") || strings.ContainsAny(t.address, "#\r\n") {
		return nil, errors.New("invalid HTTP(S) target or method")
	}
	if mediaType != "" {
		req.Header.Set("Content-Type", mediaType)
	}
	var defaults map[string]string
	if base, err := url.Parse(c.cfg.BaseURL); err == nil && sameOrigin(base, req.URL) {
		defaults = c.cfg.Headers
	}
	if err := options.apply(sc, req, defaults); err != nil {
		return nil, err
	}
	return req, nil
}

func exchange(client *http.Client, req *http.Request, label string, trial *attempt) (response, error) {
	// The trace follows redirects. Keep the first transport signal, which
	// may be for an informational response. Hooks can run concurrently.
	var first atomic.Pointer[time.Time]
	trace := &httptrace.ClientTrace{GotFirstResponseByte: func() {
		now := time.Now()
		first.CompareAndSwap(nil, &now)
	}}
	var connected atomic.Bool
	if trial != nil {
		// A successful previous hop cannot vouch for a redirect's connection.
		trace.GetConn = func(string) { connected.Store(false) }
		trace.GotConn = func(httptrace.GotConnInfo) { connected.Store(true) }
	}
	var cancel context.CancelFunc
	if trial != nil && trial.cancelAfter > 0 {
		var child context.Context
		child, cancel = context.WithCancel(req.Context())
		defer cancel()
		req = req.WithContext(child)
	}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	started := time.Now()
	res, err := client.Do(req)
	headers := time.Now()
	if err != nil {
		if trial != nil && trial.capture(err, beforeHeaders, headers.Sub(started), connected.Load()) {
			return response{}, nil
		}
		return response{}, transportError(label, "send request", err)
	}
	defer func() { _ = res.Body.Close() }()
	effective := res.Request
	if effective == nil || effective.URL == nil {
		effective = req
	}
	result := response{status: res.StatusCode, header: res.Header, headersAt: headers.Sub(started), method: effective.Method, address: effective.URL.String()}
	if at := first.Load(); at != nil && !at.After(headers) {
		result.firstByte = new(at.Sub(started))
	}
	// Measure exactly the bytes exposed to assertions, including transparent
	// gzip decompression. Never infer a size from Content-Length.
	body := observedBody{Reader: res.Body}
	limit := int64(maxResponseBytes + 1)
	// An HTTP error body can be longer than the signal. A rejected request
	// must not satisfy a cancellation check just by returning an error page.
	if cancel != nil && res.StatusCode < 400 && (res.ContentLength < 0 || res.ContentLength > trial.cancelAfter) {
		limit = trial.cancelAfter
	}
	data, err := io.ReadAll(io.LimitReader(&body, limit))
	elapsed := time.Since(started)
	if len(data) > maxResponseBytes {
		return response{}, fmt.Errorf("HTTP response from %q exceeds %d bytes", label, maxResponseBytes)
	}
	if err != nil {
		if trial != nil && trial.capture(err, bodyRead, elapsed, true) {
			return response{}, nil
		}
		return response{}, transportError(label, "read response", err)
	}
	if trial != nil {
		trial.elapsed = elapsed
		// A completed response, including 4xx and 5xx, remains a response.
		// Record cancellation only if a read reached the signal before EOF.
		if cancel != nil && int64(len(data)) == limit && !body.eof {
			cancel()
			trial.kind, trial.phase = "cancelled", bodyRead
			return response{}, nil
		}
	}
	result.body, result.elapsed = data, elapsed
	if !body.first.IsZero() {
		result.firstBody = new(body.first.Sub(started))
	}
	return result, nil
}

type observedBody struct {
	io.Reader
	first time.Time
	eof   bool
}

func (b *observedBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	b.eof = err == io.EOF
	if n > 0 && b.first.IsZero() {
		b.first = time.Now()
	}
	return n, err
}
