package redact

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"testing"
)

func TestFieldNamesWithoutConfiguredValues(t *testing.T) {
	r := New(nil)
	for _, tc := range []struct{ input, want string }{
		{"rejected bearer BADTOKEN, HTTP 401", "rejected bearer [REDACTED], HTTP 401"},
		{"Authorization: Bearer BADTOKEN\r\nStatus: 401", "Authorization: [REDACTED]\r\nStatus: 401"},
		{"proxy-AUTHORIZATION: Basic BADTOKEN", "proxy-AUTHORIZATION: [REDACTED]"},
		{"| Authorization | Bearer BADTOKEN |", "| Authorization | [REDACTED]"},
		{"Cookie: session=BADTOKEN; key=ANOTHER", "Cookie: [REDACTED]"},
		{"Set-Cookie: sid=BADTOKEN; Secure", "Set-Cookie: [REDACTED]"},
		{"X-API-Key: BADTOKEN", "X-API-Key: [REDACTED]"},
		{"GET https://user:BADTOKEN@example.org/a?signature=BADTOKEN&id=1",
			"GET https://[REDACTED]@example.org/a?signature=[REDACTED]&id=1"},
		{"GET /?key=BADTOKEN&page=2&access_token=BADTOKEN&apiKey=BADTOKEN HTTP/1.1",
			"GET /?key=[REDACTED]&page=2&access_token=[REDACTED]&apiKey=[REDACTED] HTTP/1.1"},
		{`body {"payment":{"password":"BAD\"TOKEN","amount":123,"client_secret":"BADTOKEN"}}`,
			`body {"payment":{"password":"[REDACTED]","amount":123,"client_secret":"[REDACTED]"}}`},
		{`{"Authorization": "Bearer BADTOKEN", "token": 12345}`,
			`{"Authorization": "[REDACTED]", "token": "[REDACTED]"}`},
		{`fixture.json: {"credentials":{"dbPassword":"BADTOKEN","access_key":"BADTOKEN"}}`,
			`fixture.json: {"credentials":"[REDACTED]"}`},
		{`{"secret":["BADTOKEN",{"value":1}],"ok":true}`, `{"secret":"[REDACTED]","ok":true}`},
		{"  password: BADTOKEN", "  password: [REDACTED]"},
		{"| token | BADTOKEN |", "| token | [REDACTED]"},
		{"status=401 path=$.payment.id", "status=401 path=$.payment.id"},
	} {
		if got := r.Text(tc.input); got != tc.want {
			t.Errorf("Text(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestSensitiveKey(t *testing.T) {
	for _, key := range []string{"key", "credentials", "dbPassword", "client_secret", "ACCESS-TOKEN",
		"authorization", "Cookie", "apiKey", "X-API-KEY", "api_key", "signature", "privateKey"} {
		if !SensitiveKey(key) {
			t.Errorf("missed sensitive key %q", key)
		}
	}
	for _, key := range []string{"amount", "enabled", "monkey", "tokenCount", "signatureAlgorithm"} {
		if SensitiveKey(key) {
			t.Errorf("unexpected sensitive key %q", key)
		}
	}
}

func TestKnownSecretsAndEscapedValues(t *testing.T) {
	secret := "bad \"fixture\"&?/#\n"
	encoded, _ := json.Marshal(secret)
	r := New([]string{"", secret, "bad", "1", "first", "first-longer", "first"})
	for _, form := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret),
		string(encoded[1 : len(encoded)-1]), "first-longer", "1"} {
		if got := r.Text("HTTP 401, value=" + form); got != "HTTP 401, value=[REDACTED]" {
			t.Errorf("unexpected diagnostic %q", got)
		}
	}
}

func TestErrorProtectsLogsAndReports(t *testing.T) {
	const sentinel = "REDACTION_TEST_TOKEN"
	r := New([]string{sentinel})
	cause := errors.New("invalid " + sentinel)
	wrapped := fmt.Errorf("HTTP 401: %w", cause)
	safe := r.Error(wrapped)
	if !errors.Is(safe, cause) || !errors.Is(safe, wrapped) || errors.Is(safe, errors.New("other")) {
		t.Fatal("lost error identity")
	}
	if errors.Unwrap(safe) != nil {
		t.Fatal("reporters must not reach the raw error")
	}
	var logs bytes.Buffer
	log.New(&logs, "", 0).Printf("%s %v %+v %#v %q", safe, safe, safe, safe, safe)
	report, err := json.Marshal(map[string]string{"failure": safe.Error()})
	if err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{logs.String(), string(report)} {
		if strings.Contains(output, sentinel) || !strings.Contains(output, "HTTP 401: invalid [REDACTED]") {
			t.Errorf("unexpected diagnostic %q", output)
		}
	}
}

func TestNilAndZeroValues(t *testing.T) {
	for _, r := range []*Redactor{nil, {}, New(nil)} {
		if r.Error(nil) != nil || r.Text("Cookie: secret") != "Cookie: [REDACTED]" {
			t.Fatal("missing safe defaults")
		}
	}
}
