package httpmock

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestCapturedMultipart(t *testing.T) {
	const field = "Content-Disposition: form-data; name=\"item\"; filename=\"private.bin\"\r\nX-Id: a\r\nX-Id: b\r\n\r\n"
	const raw = "\xffprivate\x00"
	capture := func(boundary string, parts ...string) recordedAttempt {
		delimiter := "--" + boundary
		req := recordedRequest{Headers: http.Header{"Content-Type": {`multipart/form-data; boundary="` + boundary + `"`}}}
		for _, p := range parts {
			req.Body = append(req.Body, delimiter+"\r\n"+p+"\r\n"...)
		}
		req.Body = append(req.Body, delimiter+"--\r\n"...)
		return recordedAttempt{request: req, requestBytesKnown: true}
	}
	meta := func(data string) any {
		return map[string]any{"name": "item", "filename": "private.bin", "headers": map[string]any{"X-Id": []any{"a", "b"}},
			"size": json.Number(fmt.Sprint(len(data))), "sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(data)))}
	}
	for _, boundary := range []string{"short", "a-longer-boundary"} {
		a := capture(boundary, field+raw, field)
		parts, err := a.multipartParts()
		if err != nil || !reflect.DeepEqual(parts, []any{meta(raw), meta("")}) {
			t.Error("lost raw bytes, order, header values or multiplicity")
		}
	}
	truncated := capture("x", field+raw)
	truncated.request.Body = truncated.request.Body[:len(truncated.request.Body)-6]
	duplicate := capture("x", field+raw)
	duplicate.request.Headers.Add("Content-Type", "multipart/form-data")
	var many []string
	for range 33 {
		many = append(many, field)
	}
	for _, a := range []recordedAttempt{
		{}, truncated, duplicate, capture("x"), capture("bad@name", field),
		capture("x", "Content-Disposition: attachment\r\n\r\nprivate"),
		capture("x", "private"), capture("x", many...), capture("x", field+strings.Repeat("x", 1<<20)),
	} {
		if _, err := a.multipartParts(); err == nil || strings.Contains(err.Error(), "private") {
			t.Error("invalid capture passed or disclosed its content")
		}
	}
}
