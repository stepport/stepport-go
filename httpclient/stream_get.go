package httpclient

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/stepport/stepport-go"
)

// startStream owns a fresh connection. Neither a retry on a stale connection
// nor a redirected GET may silently subscribe twice. Call stop even on EOF.
func (c client) startStream(ctx context.Context, name string, options requestOptions) (*http.Response, context.CancelFunc, error) {
	sc, _ := stepport.FromContext(ctx)
	t, err := c.target(sc, name)
	if err != nil {
		return nil, nil, err
	}
	if t.method != http.MethodGet {
		return nil, nil, errors.New("expected a GET target for an HTTP stream")
	}
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, nil, errors.New("an HTTP stream requires the standard HTTP transport")
	}
	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	req, err := c.newRequest(ctx, sc, t, options, nil, "")
	if err != nil {
		cancel()
		return nil, nil, err
	}
	tr := base.Clone()
	// Even on a new connection the HTTP/2 transport may retry a refused
	// stream. This explicit single-GET lifecycle uses HTTP/1.x.
	tr.Protocols = new(http.Protocols)
	tr.Protocols.SetHTTP1(true)
	tr.DisableKeepAlives = true
	tr.DisableCompression = tr.DisableCompression || slices.Contains(options.removed, "Accept-Encoding")
	client := http.Client{
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		cancel()
		tr.CloseIdleConnections()
		return nil, nil, transportError("stream", "open HTTP request", err)
	}
	return res, func() {
		cancel()
		_ = res.Body.Close()
		tr.CloseIdleConnections()
	}, nil
}
