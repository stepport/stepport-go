package httpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

func (c client) registerPages(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpclient.pages", Pattern: "I check HTTP pages from {string} against {string} within {string}",
		Usage:   "Compare ordered IDs across bounded GET pages with a local pagination fixture.",
		Example: `I check HTTP pages from "list-payments" against "pages/multiple.json" within "3s"`,
	}, c.checkPages)
}

// A page or status read can never turn into a redirect, even when a
// different endpoint allows ordinary sends to follow same-origin redirects.
func readOnlyClient(timeout time.Duration, options requestOptions) (*http.Client, error) {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("HTTP observation requires the standard transport")
	}
	tr := base.Clone()
	// Avoid an implicit GET retry on a stale reused connection or a
	// refused HTTP/2 stream. Each observation consumes its own budget.
	tr.Protocols = new(http.Protocols)
	tr.Protocols.SetHTTP1(true)
	tr.DisableKeepAlives = true
	tr.DisableCompression = tr.DisableCompression || slices.Contains(options.removed, "Accept-Encoding")
	return &http.Client{Timeout: timeout, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func observationTimeout(raw string) (time.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 || d > time.Minute {
		return 0, errors.New("expected a positive HTTP observation timeout up to 1m")
	}
	return d, nil
}

func jsonDocument(header http.Header, body []byte) (any, error) {
	media, _, err := mime.ParseMediaType(header.Get("Content-Type"))
	if err != nil || len(header.Values("Content-Type")) != 1 || media != "application/json" && !strings.HasSuffix(media, "+json") {
		return nil, errors.New("expected a JSON media type")
	}
	value, err := fixture.Decode(body)
	if err != nil {
		return nil, errors.New("invalid JSON response")
	}
	return value, nil
}

func selectedString(obj any, selector string) (string, bool) {
	values, err := stepport.JSONPath(obj, selector)
	if err != nil || len(values) != 1 {
		return "", false
	}
	value, ok := values[0].(string)
	return value, ok
}

// The expectation is independent of server order. Only the expected side
// may be sorted, so a server returning IDs in the wrong order always fails.
type pagePlan struct {
	items, id, next, cursor string
	ids                     []string
	pageCount, maxBytes     int
}

func parsePagePlan(v any) (pagePlan, error) {
	p := pagePlan{items: "$.items", id: "$.id", next: "$.nextCursor", cursor: "cursor", maxBytes: 8 << 20}
	obj, ok := v.(map[string]any)
	if !ok {
		return p, errors.New("expected a pagination object")
	}
	sortIDs := false
	for key, value := range obj {
		switch key {
		case "items", "id", "next", "cursor":
			field, ok := value.(string)
			if !ok || field == "" {
				return p, errors.New("invalid pagination field")
			}
			if key == "cursor" {
				if !httpconfig.Token(field) {
					return p, errors.New("invalid cursor parameter name")
				}
			} else if _, err := stepport.JSONPath(nil, field); err != nil {
				return p, errors.New("invalid pagination selector")
			}
			dst := map[string]*string{"items": &p.items, "id": &p.id, "next": &p.next, "cursor": &p.cursor}
			*dst[key] = field
		case "pageCount", "maxBytes":
			num, _ := value.(json.Number)
			n, err := strconv.Atoi(num.String())
			if err != nil || n <= 0 || key == "pageCount" && n > 100 || key == "maxBytes" && n > 8<<20 {
				return p, errors.New("expected pageCount 1..100 and maxBytes 1..8388608")
			}
			if key == "pageCount" {
				p.pageCount = n
			} else {
				p.maxBytes = n
			}
		case "sortIDs":
			sortIDs, ok = value.(bool)
			if !ok {
				return p, errors.New("expected boolean sortIDs")
			}
		case "ids":
			ids, ok := value.([]any)
			if !ok || len(ids) > 1000 {
				return p, errors.New("expected an array of at most 1000 IDs")
			}
			seen := map[string]bool{}
			for _, item := range ids {
				id, ok := item.(string)
				if !ok || id == "" || seen[id] {
					return p, errors.New("expected distinct nonempty string IDs")
				}
				p.ids = append(p.ids, id)
				seen[id] = true
			}
		default:
			return p, errors.New("unknown pagination field")
		}
	}
	if p.pageCount == 0 || obj["ids"] == nil {
		return p, errors.New("pagination requires pageCount and ids")
	}
	if sortIDs {
		slices.Sort(p.ids)
	}
	return p, nil
}

func (c client) checkPages(ctx context.Context, args stepport.Arguments) error {
	state := ctx.Value(stateKey{}).(*state)
	options, name := state.pending, state.requestName
	state.pending, state.requestName = requestOptions{}, ""
	if name != "" || args.DocString != nil || args.Table != nil {
		return errors.New("unexpected request name or argument for pagination")
	}
	timeout, err := observationTimeout(args.Values[2])
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	sc, _ := stepport.FromContext(ctx)
	file, err := sc.Load(args.Values[1])
	if err != nil {
		return errors.New("cannot load pagination fixture")
	}
	plan, err := parsePagePlan(file.Value)
	if err != nil {
		return err
	}
	target, err := c.target(sc, args.Values[0])
	if err != nil {
		return err
	}
	if target.method != http.MethodGet {
		return errors.New("expected a GET target for pagination")
	}
	req, err := c.newRequest(ctx, sc, target, options, nil, "")
	if err != nil {
		return err
	}
	client, err := readOnlyClient(target.timeout, options)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	return plan.walk(client, req)
}

func (p pagePlan) walk(client *http.Client, req *http.Request) error {
	query := req.URL.Query()
	if query.Has(p.cursor) {
		return errors.New("expected pagination to start without a cursor")
	}
	seen := map[string]bool{}
	read := 0
	for page := 1; ; page++ {
		if err := req.Context().Err(); err != nil {
			return err
		}
		if p.maxBytes <= 0 {
			return errors.New("HTTP page byte limit exceeded")
		}
		data, n, err := readPage(client, req, min(maxResponseBytes, p.maxBytes))
		if err != nil {
			return fmt.Errorf("HTTP page %d: %w", page, err)
		}
		p.maxBytes -= n
		rows, err := stepport.JSONPath(data, p.items)
		if err != nil || len(rows) != 1 {
			return fmt.Errorf("HTTP page %d: expected one items array", page)
		}
		items, ok := rows[0].([]any)
		if !ok {
			return fmt.Errorf("HTTP page %d: expected an items array", page)
		}
		cursor, ok := selectedString(data, p.next)
		if !ok || len(cursor) > 2048 || strings.ContainsAny(cursor, ":/\\\r\n\t ") {
			return fmt.Errorf("HTTP page %d: expected a bounded opaque cursor", page)
		}
		if len(items) == 0 && (cursor != "" || page > 1) {
			return fmt.Errorf("HTTP page %d: missing progress", page)
		}
		for _, item := range items {
			id, ok := selectedString(item, p.id)
			if !ok || read >= len(p.ids) || id != p.ids[read] {
				return fmt.Errorf("HTTP page %d: unexpected ID at position %d", page, read+1)
			}
			read++
		}
		if err := req.Context().Err(); err != nil {
			return err
		}
		if cursor == "" {
			if page != p.pageCount || read != len(p.ids) {
				return fmt.Errorf("HTTP pages ended after %d pages and %d items", page, read)
			}
			return nil
		}
		if seen[cursor] {
			return fmt.Errorf("HTTP page %d: repeated cursor", page)
		}
		if page >= p.pageCount || read >= len(p.ids) {
			return errors.New("HTTP page or item limit exceeded")
		}
		seen[cursor] = true
		query.Set(p.cursor, cursor)
		// A cursor is data, never a URL. Keep the original origin, path,
		// repeated filters and header choices on every GET.
		req = req.Clone(req.Context())
		req.URL.RawQuery = query.Encode()
	}
}

func readPage(client *http.Client, req *http.Request, limit int) (any, int, error) {
	res, err := client.Do(req)
	if err != nil {
		return nil, 0, transportError("page", "read", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, 0, diagnostic.Compare(fmt.Errorf("expected status 200, got %d", res.StatusCode), "status", "exactly", 200, int64(res.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil {
		return nil, 0, transportError("page", "read body", err)
	}
	if len(body) > limit {
		return nil, 0, errors.New("byte limit exceeded")
	}
	value, err := jsonDocument(res.Header, body)
	return value, len(body), err
}
