package httpclient

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stepport/stepport-go"
)

func TestApplyOptions(t *testing.T) {
	s := &state{}
	ctx := context.WithValue(t.Context(), stateKey{}, s)
	for _, name := range []string{"authorization", "CONTENT-TYPE", "User-Agent"} {
		if err := removeHeader(ctx, stepport.Arguments{Values: []string{name}}); err != nil {
			t.Fatal(err)
		}
	}
	opts := &s.pending
	if err := opts.header("x-custom", "override"); err != nil {
		t.Fatal(err)
	}
	if err := opts.cookie("locale", "pt-BR"); err != nil {
		t.Fatal(err)
	}
	if err := opts.cookie("Locale", "en"); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"DECLINED", "AUTHORIZED", "DECLINED"} {
		if err := opts.parameter("status", value); err != nil {
			t.Fatal(err)
		}
	}
	if err := opts.parameter("q +&", "one/two?x=y&key=+"); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodGet, "https://example.test/path?status=old&other=ok", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	defaults := map[string]string{
		"Authorization": "${notSet}", "COOKIE": "${notSet}", "X-Custom": "${notSet}", "X-Static": "default",
	}
	if err := opts.apply(new(stepport.Scenario), req, defaults); err != nil {
		t.Fatal(err)
	}
	const query = "other=ok&q+%2B%26=one%2Ftwo%3Fx%3Dy%26key%3D%2B&status=DECLINED&status=AUTHORIZED&status=DECLINED"
	if req.URL.RawQuery != query {
		t.Fatalf("unexpected query %q", req.URL.RawQuery)
	}
	if req.Header.Get("X-Custom") != "override" || req.Header.Get("X-Static") != "default" ||
		req.Header.Get("Cookie") != "locale=pt-BR; Locale=en" {
		t.Error("request overrides did not take precedence")
	}
	var wire bytes.Buffer
	if err := req.Write(&wire); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"Authorization", "Content-Type", "User-Agent"} {
		if strings.Contains(wire.String(), "\r\n"+key+":") {
			t.Errorf("removed header %s was sent", key)
		}
	}
}

func TestRejectInvalidOptions(t *testing.T) {
	for _, pair := range [][2]string{
		{"bad name", "marker"}, {"a", "marker; b=1"}, {"a", "marker\r\nInjected: 1"},
		{"a", "marker x"}, {"a", "marker,x"}, {"a", "marker\\"}, {"a", "marker\""}, {"a", "markeré"},
	} {
		err := new(requestOptions).cookie(pair[0], pair[1])
		if err == nil || strings.Contains(err.Error(), "marker") {
			t.Error("unsafe or leaked cookie")
		}
	}
	s := &state{}
	ctx := context.WithValue(t.Context(), stateKey{}, s)
	opts := &s.pending
	if err := opts.cookie("id", "1"); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		opts.cookie("id", "marker"),
		opts.header("cookie", "id=marker"),
		opts.header("X-Marker", " marker"),
		removeHeader(ctx, stepport.Arguments{Values: []string{"Cookie"}}),
		removeHeader(ctx, stepport.Arguments{Values: []string{"Host"}}),
		opts.parameter("marker\n", "x"),
	} {
		if err == nil || strings.Contains(err.Error(), "marker") {
			t.Error("expected safe validation failure")
		}
	}
	if err := opts.parameter("key", "value"); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodGet, "https://example.test/?key=marker%ZZ", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := opts.apply(new(stepport.Scenario), req, nil); err == nil || strings.Contains(err.Error(), "marker") {
		t.Error("malformed URL query was lost or leaked")
	}
}
