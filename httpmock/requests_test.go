package httpmock

import (
	"bytes"
	"context"
	"encoding/json"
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

// Supply the journal independently of routing, including calls a stricter
// mapping might have hidden. Verify captures directly in scenario state.
func TestRequestSets(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{
		"stepport.yaml": fmt.Sprintf(`fixtures: %q
assertions:
  fixtures:
    all.json: {allowExtraFields: true}
    one.yaml: {allowExtraFields: true}
    invalid.yml: {allowExtraFields: true}
`, dir),
		"all.json": `{"method":"POST","path":"/a%2Fb","body":{"amount":9007199254740993}}`,
		"one.yaml": `method: POST
path: "/${segment}"
headers:
  X-Trace: ["${trace}"]
  X-Tag: [one, two]
  Authorization: "#{absent}"
cookies: {locale: [en, es]}
query: {tag: [payment, trial]}
body: {id: "#{number}"}
`,
		"invalid.yml": `body: {id: "#{missingMatcher}"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	request := func(tag string) recordedRequest {
		return recordedRequest{
			Method: "POST", Path: "/a%2Fb",
			Headers: http.Header{
				"Content-Type": {"application/json"},
				"X-Trace":      {"original"},
				"X-Tag":        {"one", "two"},
				"Cookie":       {"locale=en; locale=es"},
			},
			Query: url.Values{"tag": {tag, "trial"}},
			Body:  []byte(`{"amount":9007199254740993,"id":5,"items":[1,2]}`),
		}
	}
	first, other := request("payment"), request("other")
	typed := request("payment")
	typed.Body = []byte(`{"id":5,"items":[1250,"1250",null]}`)
	other.Headers.Set("X-Trace", "PRIVATE")
	other.Body = []byte(`{"amount":9007199254740993,"id":9}`)
	differentTag := request("other")
	differentTag.Body = []byte(`{"amount":361827,"id":5}`)
	differentCookie := request("payment")
	differentCookie.Headers.Set("Cookie", "locale=es; locale=en")
	differentHeader := request("payment")
	differentHeader.Headers.Set("X-Tag", "one")
	repeated := request("payment")
	repeated.Headers.Add("X-Trace", "original")
	empty := request("payment")
	empty.Headers.Set("Authorization", "")
	leak := request("payment")
	leak.Headers.Set("Authorization", "PRIVATE")
	noHeaders := request("payment")
	noHeaders.Headers = nil
	changed := request("payment")
	changed.Body = []byte(`{"id":5,"amount":361827}`)
	malformed := request("payment")
	malformed.Body = []byte(`{"id":"PRIVATE`)
	wrongPath := request("payment")
	wrongPath.Path = "/PRIVATE"

	const (
		equal  = `every request to HTTP mock "bank" should have header "x-TRACE" equal to "${trace}"`
		absent = `every request to HTTP mock "bank" should omit header "authorization"`
		all    = `every request to HTTP mock "bank" should match "all.json"`
		header = `I save header "x-TRACE" from HTTP mock "bank" request matching "one.yaml" as "saved"`
		field  = `I save field "$.amount" from HTTP mock "bank" request matching "one.yaml" as "saved"`
		single = `I save the HTTP mock "bank" request field "$.items[0]" as "saved"`
	)
	both := []recordedRequest{first, first}
	for _, tc := range []struct {
		name, steps string
		calls       []recordedRequest
		fail        string
		saved       any
	}{
		{"all pass", equal + "\n    And " + absent + "\n    And " + all, both, "", "before"},
		{"empty headers prove absence", absent, []recordedRequest{{Method: "GET", Headers: http.Header{}}}, "", "before"},
		{"no calls for equality", equal, nil, "expected at least one request", nil},
		{"no calls for absence", absent, nil, "expected at least one request", nil},
		{"no calls for fixture", all, nil, "expected at least one request", nil},
		{"changed trace", equal, []recordedRequest{first, other}, "one matching value", nil},
		{"repeated trace", equal, []recordedRequest{first, repeated}, "one matching value", nil},
		{"empty credential", absent, []recordedRequest{first, empty}, "to be absent", nil},
		{"leaked credential", absent, []recordedRequest{first, leak}, "to be absent", nil},
		{"missing headers", absent, []recordedRequest{first, noHeaders}, "details unavailable", nil},
		{"malformed header name", strings.Replace(absent, "authorization", "bad key", 1), both, "invalid header name", nil},
		{"unknown placeholder", strings.Replace(equal, "${trace}", "${missing}", 1), both, "invalid header expectation", nil},
		{"wrong path", all, []recordedRequest{first, wrongPath}, "1 of 2", nil},
		{"changed amount", all, []recordedRequest{first, changed}, "1 of 2", nil},
		{"no capture on duplicates", header, both, "one matching request, got 2", nil},
		{"singular with no calls", single, nil, "expected one request, got 0", nil},
		{"singular with two calls", single, []recordedRequest{typed, other}, "expected one request, got 2", nil},
		{"single numeric field", single, []recordedRequest{typed}, "", json.Number("1250")},
		{"single null field", strings.Replace(single, "[0]", "[2]", 1), []recordedRequest{typed}, "", nil},
		{"single missing field", strings.Replace(single, "[0]", "[3]", 1), []recordedRequest{typed}, "expected one match, got 0", nil},
		{"no matches", field, []recordedRequest{other}, "one matching request, got 0", nil},
		{"cookie order", field, []recordedRequest{differentCookie}, "one matching request, got 0", nil},
		{"header multiplicity", field, []recordedRequest{differentHeader}, "one matching request, got 0", nil},
		{"no calls", field, nil, "one matching request, got 0", nil},
		{"missing details", field, []recordedRequest{first, {}}, "details unavailable", nil},
		{"missing headers during selection", field, []recordedRequest{first, noHeaders}, "details unavailable", nil},
		{"invalid body", header, []recordedRequest{first, malformed}, "invalid recorded request body", nil},
		{"invalid matcher", strings.Replace(field, "one.yaml", "invalid.yml", 1), both, "cannot evaluate request fixture", nil},
		{"bad format", strings.Replace(all, "all.json", "all.xml", 1), both, "JSON or YAML", nil},
		{"multiple header values", strings.Replace(header, "x-TRACE", "X-Tag", 1), []recordedRequest{first}, "expected one value", nil},
		{"missing header", strings.Replace(header, "x-TRACE", "X-Missing", 1), []recordedRequest{first}, "expected one value", nil},
		{"invalid selector", strings.Replace(field, "$.amount", "$..items", 1), []recordedRequest{typed}, "expected one value", nil},
		{"missing field", strings.Replace(field, "$.amount", "$.items[3]", 1), []recordedRequest{typed}, "expected one value", nil},
		{"filtered null", strings.Replace(field, "$.amount", "$.items[-1]", 1), []recordedRequest{other, typed}, "", nil},
		{"filtered string", strings.Replace(field, "$.amount", "$.items[1]", 1), []recordedRequest{typed, other}, "", "1250"},
		{"multiple field values", strings.Replace(field, "$.amount", "$.items[*]", 1), []recordedRequest{first}, "expected one value", nil},
		{"header selection", header, []recordedRequest{other, first}, "", "original"},
		{"typed field selection by query", field, []recordedRequest{differentTag, first}, "", json.Number("9007199254740993")},
		{"selection leaves singular strict", header + "\n    And " + `the HTTP mock "bank" request should match "all.json"`,
			[]recordedRequest{first, other}, "expected one request, got 2", "original"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := stepport.New(stepport.WithConfig(filepath.Join(dir, "stepport.yaml")))
			s.Use(testJournal{requests: tc.calls})
			var state *stepport.Scenario
			var report bytes.Buffer
			feature := "Feature: requests\n  Scenario: retry\n    Then " + tc.steps + "\n"
			status := godog.TestSuite{
				ScenarioInitializer: func(sc *godog.ScenarioContext) {
					s.Register(sc)
					sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
						state, _ = stepport.FromContext(ctx)
						if err := state.Set("saved", "before"); err != nil {
							return ctx, err
						}
						if err := state.Set("segment", "a%2Fb"); err != nil {
							return ctx, err
						}
						return ctx, state.Set("trace", "original")
					})
				},
				Options: &godog.Options{
					Output: &report, Format: "progress", NoColors: true, Strict: true,
					FeatureContents: []godog.Feature{{Name: "requests.feature", Contents: []byte(feature)}},
				},
			}.Run()
			got := report.String()
			if state == nil || (status == 0) != (tc.fail == "") || !strings.Contains(got, tc.fail) ||
				strings.Contains(got, "PRIVATE") || strings.Contains(got, "361827") {
				t.Fatalf("exit %d, expected %q: %s", status, tc.fail, got)
			}
			want := tc.saved
			// A successful null capture overwrites the old value. A rejected
			// capture must not unset the key or write an intermediate value.
			if want == nil && tc.fail != "" {
				want = "before"
			}
			if saved, ok := state.Get("saved"); !ok || saved != want {
				t.Errorf("saved value %v (%T), present %t, expected %v (%T)", saved, saved, ok, want, want)
			}
		})
	}
}
