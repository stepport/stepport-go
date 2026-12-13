package httpclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/fixture"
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
		path, err := requestPath(sc, ep.Path)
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
		return t, errors.New("unknown HTTP endpoint")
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
		resolved, err := requestPath(sc, path)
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

// Expand each dynamic segment independently. A slash in a value belongs to
// the parameter, and cannot change the number of segments on the wire.
func requestPath(sc *stepport.Scenario, path string) (string, error) {
	if !httpconfig.Path(path) {
		return "", errors.New("expected a single leading slash and no query or fragment")
	}
	// Escape only inserted data, preserving percent escapes in the
	// template. Never decode the path before recognising placeholders.
	resolved, err := fixture.String(path, func(ref string) (any, error) {
		value, err := sc.Interpolate("${" + ref + "}")
		if err != nil {
			return nil, err
		}
		if value == "" {
			return nil, errors.New("empty HTTP path parameter")
		}
		return url.PathEscape(value), nil
	})
	if err != nil {
		return "", err
	}
	for part := range strings.SplitSeq(resolved, "/") {
		v, err := url.PathUnescape(part)
		if err != nil || v == "." || v == ".." {
			return "", errors.New("invalid HTTP path segment")
		}
	}
	return resolved, nil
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

func (c client) sendEmpty(ctx context.Context, args stepport.Arguments) error {
	return c.execute(ctx, args, false)
}

func (c client) send(ctx context.Context, args stepport.Arguments) error {
	return c.execute(ctx, args, true)
}

func (c client) execute(ctx context.Context, args stepport.Arguments, withBody bool) error {
	s := ctx.Value(stateKey{}).(*state)
	options, name := s.pending, s.requestName
	s.pending, s.requestName, s.last = requestOptions{}, "", response{}
	sc, _ := stepport.FromContext(ctx)
	t, err := c.target(sc, args.Values[0])
	if err != nil {
		return err
	}
	var body []byte
	var mediaType string
	if withBody {
		body, mediaType, err = requestBody(sc, args)
		if err != nil {
			return err
		}
	} else if args.DocString != nil || args.Table != nil {
		return errors.New("unexpected argument for a bodyless HTTP request")
	}
	req, err := http.NewRequestWithContext(ctx, t.method, t.address, bytes.NewReader(body))
	if err != nil || req.URL.Hostname() == "" || req.URL.User != nil ||
		(req.URL.Scheme != "http" && req.URL.Scheme != "https") || strings.ContainsAny(t.address, "#\r\n") {
		return errors.New("invalid HTTP(S) target or method")
	}
	if withBody {
		req.Header.Set("Content-Type", mediaType)
	}
	var defaults map[string]string
	if base, err := url.Parse(c.cfg.BaseURL); err == nil && sameOrigin(base, req.URL) {
		defaults = c.cfg.Headers
	}
	if err := options.apply(sc, req, defaults); err != nil {
		return err
	}
	client := http.Client{Timeout: t.timeout, CheckRedirect: t.redirect}
	// The standard transport adds gzip even after Header.Del. Disable
	// that behaviour for this send without mutating a shared transport.
	if slices.Contains(options.removed, "Accept-Encoding") {
		base, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			return errors.New("removing Accept-Encoding requires the standard HTTP transport")
		}
		tr := base.Clone()
		tr.DisableCompression = true
		defer tr.CloseIdleConnections()
		client.Transport = tr
	}
	label := t.endpoint
	if label == "" {
		label = "direct request"
	}
	started := time.Now()
	res, err := client.Do(req)
	if err != nil {
		return transportError(label, "send request", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))
	elapsed := time.Since(started)
	if err != nil {
		return transportError(label, "read response", err)
	}
	if len(data) > maxResponseBytes {
		return fmt.Errorf("HTTP response from %q exceeds %d bytes", label, maxResponseBytes)
	}
	s.record(name, t.method, t.endpoint, response{status: res.StatusCode, body: data, header: res.Header, elapsed: elapsed})
	return nil
}
