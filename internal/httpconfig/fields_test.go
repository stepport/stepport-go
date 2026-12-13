package httpconfig

import (
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strings"
	"testing"
)

func TestRequestPath(t *testing.T) {
	lookup := func(ref string) (string, error) {
		switch ref {
		case "${filename}":
			return "a/b?c#d%20", nil
		case "${empty}":
			return "", nil
		default:
			return "", errors.New("unknown")
		}
	}
	path, err := RequestPath(lookup, "/files/report%20${filename}/%24%7Bx%7D")
	if err != nil || path != "/files/report%20a%2Fb%3Fc%23d%2520/%24%7Bx%7D" {
		t.Errorf("unexpected path %q, %v", path, err)
	}
	for _, input := range []string{"//host", "/a?b", "/../file", "/%2e", "/%zz", "/${empty}", "/${unknown}"} {
		if _, err := RequestPath(lookup, input); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}

func FuzzRequestPath(f *testing.F) {
	for _, id := range []string{"", ".", "..", "a/b?c#d", "%2F", "€ + 1", "${other}", "\r\n"} {
		f.Add(id)
	}
	f.Fuzz(func(t *testing.T, id string) {
		if len(id) > 4096 {
			return
		}
		path, err := RequestPath(func(string) (string, error) { return id, nil }, "/payments/${id}/refund")
		if id == "" || id == "." || id == ".." {
			if err == nil {
				t.Fatalf("accepted invalid segment %q", id)
			}
			return
		}
		// Split the wire path before unescaping. An embedded slash belongs
		// to the ID and must never introduce another route segment.
		parts := strings.Split(path, "/")
		if err != nil || len(parts) != 4 || parts[0] != "" || parts[1] != "payments" ||
			parts[3] != "refund" || strings.ContainsAny(path, "?#\r\n") {
			t.Fatalf("payment route changed: %q, %v", path, err)
		}
		got, err := url.PathUnescape(parts[2])
		if err != nil || got != id {
			t.Fatalf("decoded ID = %q, %v, want %q", got, err, id)
		}
	})
}

func TestFields(t *testing.T) {
	if !Token("X-Trace") || !HeaderName("X-Trace") || HeaderName("tRaNsFeR-EnCoDing") || HeaderName("X:trace") {
		t.Error("unexpected header name validation")
	}
	if !HeaderValue("a\tb") || HeaderValue(" x") || HeaderValue("x\r\nmore") {
		t.Error("unexpected header value validation")
	}
}

func TestEncodeBody(t *testing.T) {
	for _, tc := range []struct {
		format      string
		input       any
		want, media string
	}{
		{"json", json.Number("9007199254740993"), "9007199254740993", "application/json"},
		{"yaml", nil, "null", "application/json"},
		{"xml", "<a/>", "<a/>", "application/xml"},
		{"text", "line\n", "line\n", "text/plain; charset=utf-8"},
		{"json", math.Inf(1), "", ""},
		{"table", nil, "", ""},
	} {
		data, media, err := EncodeBody(tc.format, tc.input)
		if (err != nil) != (tc.media == "") || string(data) != tc.want || media != tc.media {
			t.Errorf("%s: %q, %q, %v", tc.format, data, media, err)
		}
	}
}
