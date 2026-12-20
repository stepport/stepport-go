package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

func (c *strictChecker) clearOptions() {
	clear(c.overrides)
	c.query, c.dynamicHeader = false, false
}

// Match newRequest's origin and header precedence without resolving a URL
// or evaluating default templates that this request will override.
func (c *strictChecker) defaults(address string) string {
	if c.client.BaseURL == "" || len(c.client.Headers) == 0 {
		return ""
	}
	if !strings.HasPrefix(address, "/") {
		base, _ := url.Parse(c.client.BaseURL)
		target, err := url.Parse(address)
		if err != nil || target.Host == "" {
			c.deferred = true
			return ""
		}
		if base == nil || base.Scheme != target.Scheme || base.Host != target.Host {
			return ""
		}
	}
	for key, value := range c.client.Headers {
		if c.overrides[http.CanonicalHeaderKey(key)] || c.dynamicHeader {
			continue
		}
		if msg := c.references(value); msg != "" {
			return msg
		}
	}
	return ""
}

func (c *strictChecker) target(raw string, get bool) string {
	defer c.clearOptions()
	method, address, direct := strings.Cut(raw, " ")
	if ep, ok := c.client.Endpoints[raw]; ok {
		method, _ = ep["method"].(string)
		address, _ = ep["path"].(string)
	} else if !direct {
		if c.dynamic(raw) {
			return ""
		}
		return "unknown HTTP endpoint, configure an alias or use a method and URL"
	} else {
		if !httpconfig.Token(method) || address == "" || strings.ContainsAny(address, " \t\r\n#") {
			return "expected a method and HTTP target"
		}
		path, query, _ := strings.Cut(address, "?")
		if strings.Contains(query, "${") {
			return "use the HTTP query table for dynamic parameters"
		}
		if _, err := url.ParseQuery(query); err != nil {
			return "invalid HTTP query"
		}
		if strings.HasPrefix(path, "/") {
			if !httpconfig.Path(path) || c.client.BaseURL == "" {
				return "use an absolute HTTP URL or configure baseURL and a path with one leading slash"
			}
		} else if !c.dynamic(path) && !httpconfig.BaseURL(path) {
			return "expected an absolute HTTP URL or a path starting with a slash"
		}
	}
	if get && method != "GET" {
		return "this operation requires an HTTP GET target"
	}
	if msg := c.references(address); msg != "" {
		return msg
	}
	return c.defaults(address)
}

func (c *strictChecker) clientStep(id string, v []string, step *godog.Step) string {
	switch id {
	case "httpclient.headers":
		for _, row := range step.Argument.DataTable.Rows[1:] {
			key := row.Cells[0].Value
			if c.dynamic(key) {
				c.dynamicHeader = true
			}
			c.overrides[http.CanonicalHeaderKey(key)] = true
		}
	case "httpclient.removeHeader":
		c.overrides[http.CanonicalHeaderKey(v[0])] = true
	case "httpclient.cookies":
		c.overrides["Cookie"] = true
	case "httpclient.query":
		c.query = true
	case "httpclient.name":
		if c.name != "" || c.named[v[0]] || strings.TrimSpace(v[0]) != v[0] {
			return "use a unique request name before a send"
		}
		c.name = v[0]
	case "httpclient.select", "httpclient.namedStatus":
		completed, exists := c.named[v[0]]
		if !exists && !c.dynamic(v[0]) {
			if id == "httpclient.namedStatus" {
				return "name and send the request before checking its status by name"
			}
			return "name and send the request before selecting its response"
		}
		if !completed {
			c.deferred = true
		}
		if id == "httpclient.select" {
			c.response, c.attempt = true, false
		}
	case "httpclient.send", "httpclient.sendFile", "httpclient.sendInline", "httpclient.form", "httpclient.multipart",
		"httpclient.attempt", "httpclient.cancel", "httpclient.poll":
		if id == "httpclient.poll" {
			if c.query {
				return "HTTP polling does not accept pending query parameters"
			}
			c.clearOptions()
			if !c.response {
				return "select the submission response before polling"
			}
		} else {
			if id == "httpclient.form" || id == "httpclient.multipart" {
				c.overrides["Content-Type"] = true
			}
			if msg := c.target(v[0], false); msg != "" {
				return msg
			}
		}
		c.response = true
		c.attempt = id == "httpclient.attempt" || id == "httpclient.cancel"
		// A failed explicit attempt records no named response. Keep a
		// possible name until the outcome is known, allowing a retry.
		c.attemptName = c.name
		if c.name != "" {
			c.named[c.name] = !c.attempt
			c.name = ""
		}
	case "httpclient.failure", "httpclient.attemptElapsed":
		if !c.attempt {
			return "make an explicit HTTP attempt before checking its outcome"
		}
		if id == "httpclient.failure" {
			delete(c.named, c.attemptName)
			c.response = false
		}
	case "httpclient.download", "httpclient.downloadBounded", "httpclient.pages", "httpclient.openStream":
		if c.name != "" {
			return "request names apply only to buffered sends"
		}
		target := v[0]
		if id == "httpclient.openStream" {
			if _, exists := c.streams[v[0]]; exists || len(c.streams) >= 32 || strings.TrimSpace(v[0]) != v[0] {
				return "use at most 32 unique HTTP stream names"
			}
			c.streams[v[0]] = "open"
			for _, row := range step.Argument.DataTable.Rows[1:] {
				if row.Cells[0].Value == "format" {
					c.streamFormats[v[0]] = row.Cells[1].Value
				}
			}
			target = v[1]
		}
		if id != "httpclient.pages" {
			c.response, c.attempt = false, false
		}
		if strings.HasPrefix(id, "httpclient.download") {
			c.download = true
		}
		return c.target(target, true)
	case "httpclient.downloadHeader", "httpclient.downloadSaveHeader", "httpclient.downloadStatus", "httpclient.downloadDigest", "httpclient.downloadSize", "httpclient.downloadUnavailable":
		if !c.download {
			return "complete a download before checking its measurements"
		}
	case "httpclient.streamHeader", "httpclient.streamEvent", "httpclient.streamRecord", "httpclient.streamField", "httpclient.streamEnd",
		"httpclient.streamTrailer", "httpclient.cancelStream", "httpclient.nextEvent", "httpclient.eventType", "httpclient.eventID":
		if c.dynamic(v[0]) {
			return ""
		}
		status := c.streams[v[0]]
		format := c.streamFormats[v[0]]
		switch {
		case id == "httpclient.streamTrailer":
			if status != "ended" {
				return "confirm the stream ended before checking trailers"
			}
		case status != "open" && status != "record" && status != "event":
			return "open the named HTTP stream before reading or closing it"
		case id == "httpclient.streamField" && status == "open":
			return "read a stream record or event before checking a field"
		case (id == "httpclient.eventType" || id == "httpclient.eventID") && status != "event":
			return "read an SSE event on this stream before checking its type or ID"
		case id == "httpclient.streamEnd":
			c.streams[v[0]] = "ended"
		case id == "httpclient.cancelStream":
			c.streams[v[0]] = "cancelled"
		case id == "httpclient.streamRecord":
			if format == "sse" {
				return "read the next SSE event on this stream"
			}
			c.streams[v[0]] = "record"
		case id == "httpclient.streamEvent" || id == "httpclient.nextEvent":
			if format == "ndjson" {
				return "read the next NDJSON record on this stream"
			}
			c.streams[v[0]] = "event"
		}
	case "httpclient.concurrent":
		return c.concurrent(step.Argument.DocString)
	case "httpclient.concurrentStatuses", "httpclient.concurrentSelect":
		if c.group == 0 {
			return "send concurrent requests before checking the group"
		}
		if id == "httpclient.concurrentSelect" {
			c.response, c.attempt = true, false
		}
	default:
		if !c.response {
			return "send a request or select its response before checking it"
		}
	}
	return ""
}

func (c *strictChecker) concurrent(doc *godog.DocString) string {
	if c.query || len(c.overrides) != 0 {
		return "set request options inside the concurrent group"
	}
	value, err := fixture.Document(doc.MediaType, []byte(doc.Content))
	rows, ok := value.([]any)
	if err != nil || !ok || len(rows) < 2 || len(rows) > 8 {
		return "expected a list of 2 to 8 concurrent requests"
	}
	if c.name != "" {
		return "name concurrent requests inside the group"
	}
	for _, entry := range rows {
		row, _ := entry.(map[string]any)
		name, _ := row["name"].(string)
		target, _ := row["target"].(string)
		if !httpconfig.Token(name) || len(name) > 64 || c.named[name] {
			return "expected unique concurrent request names of up to 64 characters"
		}
		c.named[name] = true
		headers, _ := row["headers"].(map[string]any)
		for key := range headers {
			c.overrides[http.CanonicalHeaderKey(key)] = true
		}
		if msg := c.target(target, false); msg != "" {
			return msg
		}
		if raw, ok := row["timeout"]; ok {
			timeout, _ := raw.(string)
			if msg := c.duration(timeout, true, 30*time.Second); msg != "" {
				return msg
			}
		}
		if raw, ok := row["file"]; ok {
			path, _ := raw.(string)
			if msg := c.file(path, false); msg != "" {
				return msg
			}
		}
		if msg := c.template(row["json"]); msg != "" {
			return msg
		}
		if msg := c.template(row["headers"]); msg != "" {
			return msg
		}
	}
	c.response, c.attempt, c.group = true, false, len(rows)
	return ""
}

func (c *strictChecker) table(id string, table *godog.Table) string {
	if (id == "httpclient.form" || id == "httpclient.multipart") && len(table.Rows) > 33 {
		return "expected 1 to 32 form entries"
	}
	seen := map[string]bool{}
	dynamicKey := false
	for _, row := range table.Rows[1:] {
		if len(row.Cells) != len(table.Rows[0].Cells) {
			return "expected the same number of cells in every row"
		}
		for i, cell := range row.Cells {
			if id == "httpclient.multipart" && i != 2 {
				continue
			}
			if msg := c.references(cell.Value); msg != "" {
				return msg
			}
		}
		switch id {
		case "httpclient.multipart":
			if file := row.Cells[3].Value; file != "" {
				if msg := c.file(file, true); msg != "" {
					return msg
				}
			}
		case "httpclient.openStream":
			key, raw := row.Cells[0].Value, row.Cells[1].Value
			if c.dynamic(key) {
				dynamicKey = true
				continue
			}
			if seen[key] {
				return "duplicate HTTP stream option"
			}
			seen[key] = true
			if c.dynamic(raw) {
				continue
			}
			switch key {
			case "format":
				if raw != "sse" && raw != "ndjson" {
					return "expected HTTP stream format sse or ndjson"
				}
			case "total", "first", "idle":
				if msg := c.duration(raw, true, 0); msg != "" {
					return msg
				}
			case "records", "bytes", "recordBytes":
				maximum := map[string]int{"records": 1000, "bytes": 8 << 20, "recordBytes": 64 << 10}
				n, err := strconv.Atoi(raw)
				if err != nil || n < 1 || n > maximum[key] {
					return "HTTP stream option exceeds its supported range"
				}
			default:
				return "unknown HTTP stream option"
			}
		}
	}
	if id == "httpclient.openStream" && !seen["format"] && !dynamicKey {
		return "specify an HTTP stream format"
	}
	return ""
}
