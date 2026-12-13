package httpmock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

// Exercise the inspection contract without a request matcher or provider.
type testJournal struct {
	requests []recordedRequest
	err      error
}

func (j testJournal) calls(context.Context) ([]recordedRequest, error) { return j.requests, j.err }
func (testJournal) remove(context.Context) error                       { return nil }
func (testJournal) Name() string                                       { return "httpmock" }

func (j testJournal) Register(r *stepport.Registry) error {
	r.Before(func(ctx context.Context) (context.Context, error) {
		return context.WithValue(ctx, activeKey{}, activeMocks{"bank": j}), nil
	})
	registerChecks(r)
	return nil
}

func TestInspectRecordedRequests(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{
		"stepport.yaml": fmt.Sprintf(`fixtures: %q
assertions:
  fixtures:
    partial.json: {allowExtraFields: true}
    wrong.yaml: {allowExtraFields: true}
`, dir),
		"partial.json": `{
          "method":"POST", "path":"/customers/a%2Fb",
          "headers":{"X-Trace":["abc"],"X-Tag":["A","B"]},
          "query":{"tag":["one","two","one"]},
          "cookies":{"kind":["a","b"], "Kind":["c"]},
          "body":{"amount":9007199254740993, "pending":null}
        }`,
		"wrong.yaml": "body: {token: 2}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	request := recordedRequest{
		Method: "POST", Path: "/customers/a%2Fb",
		Headers: http.Header{
			"Content-Type":  {"application/payments+json; charset=utf-8"},
			"X-Trace":       {"abc"},
			"X-Tag":         {"A", "B"},
			"Cookie":        {"kind=a; Kind=c; kind=b"},
			"Authorization": {"Bearer PRIVATE"},
		},
		Query: url.Values{"tag": {"one", "two", "one"}},
		Body:  []byte(`{"amount":9007199254740993, "token":371947, "pending":null, "meta":[1,2]}`),
	}
	for _, tt := range []struct {
		name, steps string
		count       int
		want        string
	}{
		{"empty", `the HTTP mock "bank" should not have been called`, 0, ""},
		{"several", `the HTTP mock "bank" should have been called 2 times`, 2, ""},
		{"single", `the HTTP mock "bank" should have been called once
    And the HTTP mock "bank" request header "x-TRACE" should equal "abc"
    And I save the HTTP mock "bank" request field "$.amount" as "fee"
    And the HTTP mock "bank" request field "$.amount" should equal "${fee}"
    And the HTTP mock "bank" request should match "partial.json"`, 1, ""},
		{"absent", `the HTTP mock "missing" should not have been called`, 0, "is not enabled"},
		{"count", `the HTTP mock "bank" should not have been called`, 1, "expected 0 calls, got 1"},
		{"noncanonical one", `the HTTP mock "bank" should have been called 1 times`, 1, "use once"},
		{"noncanonical zero", `the HTTP mock "bank" should have been called 0 times`, 0, "negative form"},
		{"overflow", `the HTTP mock "bank" should have been called 999999999999999999999 times`, 1, "out of range"},
		{"no request", `the HTTP mock "bank" request should match "partial.json"`, 0, "expected one request, got 0"},
		{"ambiguous request", `I save the HTTP mock "bank" request field "$.amount" as "fee"`, 2, "expected one request, got 2"},
		{"unavailable", `the HTTP mock "bank" should not have been called`, -1, "journal unavailable"},
		{"bad header", `the HTTP mock "bank" request header "invalid name" should equal "A"`, 1, "invalid header name"},
		{"repeated header", `the HTTP mock "bank" request header "X-Tag" should equal "A"`, 1, "expected one value for header"},
		{"secret header", `the HTTP mock "bank" request header "Authorization" should equal "test"`, 1, "value mismatch"},
		{"no coercion", `the HTTP mock "bank" request field "$.amount" should equal "9007199254740993"`, 1, "value mismatch"},
		{"missing field", `the HTTP mock "bank" request field "$.missing" should equal "test"`, 1, "expected one match, got 0"},
		{"many fields", `the HTTP mock "bank" request field "$.meta[*]" should equal "test"`, 1, "expected one match, got 2"},
		{"secret field", `the HTTP mock "bank" request field "$.token" should equal "test"`, 1, "value mismatch"},
		{"secret fixture", `the HTTP mock "bank" request should match "wrong.yaml"`, 1, "$.body.token: value mismatch"},
		{"save missing", `I save the HTTP mock "bank" request field "$.unknown" as "fee"`, 1, "expected one match, got 0"},
		{"missing header variable", `the HTTP mock "bank" request header "X-Trace" should equal "${missing}"`, 1, "missing field"},
		{"missing field variable", `the HTTP mock "bank" request field "$.amount" should equal "${missing}"`, 1, "missing field"},
		{"inspection unavailable", `the HTTP mock "bank" request should match "partial.json"`, -1, "journal unavailable"},
		{"wrong fixture format", `the HTTP mock "bank" request should match "request.xml"`, 1, "JSON or YAML request fixture"},
		{"extra argument", `the HTTP mock "bank" should have been called once
        | unneeded |`, 1, "unexpected argument"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			j := testJournal{}
			if tt.count < 0 {
				j.err = errors.New("journal unavailable")
			}
			for range tt.count {
				j.requests = append(j.requests, request)
			}
			s := stepport.New(stepport.WithConfig(filepath.Join(dir, "stepport.yaml")))
			s.Use(j)
			if err := s.Validate(); err != nil {
				t.Fatal(err)
			}
			var report bytes.Buffer
			feature := "Feature: inspect\n  Scenario: read\n    Then " + tt.steps + "\n"
			status := godog.TestSuite{
				ScenarioInitializer: s.Register,
				Options: &godog.Options{
					Output: &report, Format: "progress", NoColors: true, Strict: true,
					FeatureContents: []godog.Feature{{Name: "inspect.feature", Contents: []byte(feature)}},
				},
			}.Run()
			got := report.String()
			if (status == 0) != (tt.want == "") || !strings.Contains(got, tt.want) || strings.Contains(got, "PRIVATE") || strings.Contains(got, "371947") {
				t.Fatalf("exit %d, expected %q: %s", status, tt.want, got)
			}
		})
	}
}

func TestMockRequestSelectors(t *testing.T) {
	for _, tt := range []struct {
		media, body, path string
		value             any
	}{
		{"application/statement+yaml", "fee: 9007199254740993", "$.fee", json.Number("9007199254740993")},
		{"application/xml", `<payment ref="A"/>`, "/payment/@ref", "A"},
		{"", `{"fee":null}`, "$.fee", nil},
	} {
		req := recordedRequest{Headers: http.Header{"Content-Type": {tt.media}}, Body: []byte(tt.body)}
		if value, err := req.field(tt.path); err != nil || value != tt.value {
			t.Errorf("%q: got %v (%T), %v", tt.media, value, value, err)
		}
	}
	req := recordedRequest{Body: []byte("PRIVATE")}
	for _, path := range []string{"unsupported", "$.fee", "/payment"} {
		if _, err := req.field(path); err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Errorf("%s: expected safe diagnostic, got %v", path, err)
		}
	}
	if value, err := req.bodyValue(false); err != nil || value != "PRIVATE" {
		t.Errorf("plain body: got %v, %v", value, err)
	}
}

func TestIncompleteRequestData(t *testing.T) {
	args := stepport.Arguments{Values: []string{"bank", "partial.json"}}
	ctx := context.WithValue(t.Context(), activeKey{}, activeMocks{"bank": testJournal{requests: []recordedRequest{{}}}})
	if err := inspectOne(checkRequest)(ctx, args); err == nil || !strings.Contains(err.Error(), "details unavailable") {
		t.Errorf("missing request record: %v", err)
	}
	req := recordedRequest{Headers: http.Header{"Content-Type": {"application/json"}}, Body: []byte("{PRIVATE")}
	if err := checkRequest(nil, req, []string{"partial.json"}); err == nil || strings.Contains(err.Error(), "PRIVATE") {
		t.Errorf("expected redacted body error, got %v", err)
	}
	req.Body = nil
	if value, err := req.bodyValue(false); err != nil || value != "" {
		t.Errorf("empty body: got %v, %v", value, err)
	}
}
