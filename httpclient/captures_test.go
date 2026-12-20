package httpclient

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

// Drive the registered capture itself and inspect its destination, including
// after a failed step. A stored nil must be distinguishable from no binding.
func TestCaptureBoundaries(t *testing.T) {
	suite := stepport.New()
	suite.Use(New())
	const body = `{"items":[9007199254740993,"9007199254740993",null]}`
	const xmlBody = `<items><item>first</item><item>second</item></items>`
	check := func(t *testing.T, payload, step string, values []string, want any, fail string) {
		t.Helper()
		var out bytes.Buffer
		var sc *stepport.Scenario
		var current *state
		var receipt *download
		runner := godog.TestSuite{
			ScenarioInitializer: func(s *godog.ScenarioContext) {
				suite.Register(s)
				s.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
					sc, _ = stepport.FromContext(ctx)
					current = ctx.Value(stateKey{}).(*state)
					header := make(http.Header)
					for _, value := range values {
						header.Add("X-Test", value)
					}
					current.last = response{status: 201, header: header.Clone(), body: []byte(payload)}
					receipt = &download{status: 206, header: header, decoded: downloadStats{size: 13, digest: "retained"}}
					current.download = receipt
					return ctx, sc.Set("saved", "before")
				})
			},
			Options: &godog.Options{
				Output: &out, Strict: true, Format: "progress", NoColors: true, DefaultContext: t.Context(),
				FeatureContents: []godog.Feature{{Name: "captures.feature", Contents: []byte("Feature: Capture\nScenario: Save one\nThen " + step + "\n")}},
			},
		}
		status := runner.Run()
		if current == nil || (status == 0) != (fail == "") || !strings.Contains(out.String(), fail) {
			t.Fatalf("expected %q: %s", fail, &out)
		}
		if fail != "" {
			want = "before"
		}
		if got, ok := sc.Get("saved"); !ok || got != want {
			t.Errorf("saved %v (%T), present %v, want %v (%T)", got, got, ok, want, want)
		}
		if current.last.status != 201 || string(current.last.body) != payload || current.download != receipt ||
			!slices.Equal(current.last.header.Values("X-Test"), values) || !slices.Equal(receipt.header.Values("X-Test"), values) ||
			receipt.status != 206 || receipt.decoded.digest != "retained" || receipt.decoded.size != 13 {
			t.Fatal("capture changed the selected response or download")
		}
	}
	data, err := os.ReadFile("../spec/http-downloads.json")
	var spec struct {
		HeaderCaptures []struct {
			Name, Error string
			Values      []string
			Capture     *string
		}
	}
	if err != nil || json.Unmarshal(data, &spec) != nil || len(spec.HeaderCaptures) == 0 {
		t.Fatal("invalid download header cases")
	}
	for _, source := range []string{"download", "response"} {
		for _, tc := range spec.HeaderCaptures {
			t.Run(source+"/"+tc.Name, func(t *testing.T) {
				var want, fail string
				if tc.Capture != nil {
					want = *tc.Capture
				} else if tc.Error == "selection" {
					fail = "expected one HTTP " + source + " header value"
				} else {
					t.Fatal("missing outcome")
				}
				check(t, body, `I save the HTTP `+source+` header "x-TEST" as "saved"`, tc.Values, want, fail)
			})
		}
	}
	for _, tc := range []struct {
		name, payload, path string
		want                any
		fail                string
	}{
		{"number", body, "$.items[0]", json.Number("9007199254740993"), ""},
		{"text", body, "$.items[1]", "9007199254740993", ""},
		{"null", body, "$.items[-1]", nil, ""},
		{"missing", body, "$.items[3]", nil, "missing HTTP response field"},
		{"multiple", body, "$.items[*]", nil, "expected one match"},
		{"unsupported", body, "$..items", nil, "unsupported HTTP response selector"},
		{"XPath starts at one", xmlBody, "/items/item[1]", "first", ""},
		{"XPath zero", xmlBody, "/items/item[0]", nil, "XPath"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			check(t, tc.payload, `I save the HTTP response field "`+tc.path+`" as "saved"`, nil, tc.want, tc.fail)
		})
	}
	check(t, body, `I save the HTTP download header "bad name" as "saved"`, nil, nil, "invalid HTTP download header")
	check(t, body, `I save the HTTP download header "X-Test" as "saved.x"`, []string{"new"}, nil, "invalid scenario key")
}

func TestCaptureUsesDistinctResultsWithoutResending(t *testing.T) {
	const payload = "receipt\xff"
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/payment":
			w.Header().Set("ETag", `"v2"`)
			w.Header().Set("X-Receipt-SHA256", "wrong-source")
			writeResponse(t, w, `{"id":17}`)
		case "/receipt":
			w.Header().Set("ETag", `"wrong-source"`)
			w.Header().Set("X-Receipt-SHA256", fmt.Sprintf("%X", sha256.Sum256([]byte(payload))))
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			if _, err := z.Write([]byte(payload)); err != nil {
				t.Error(err)
			}
			if err := z.Close(); err != nil {
				t.Error(err)
			}
		default:
			t.Error("unexpected request")
		}
	}))
	defer server.Close()
	config := filepath.Join(t.TempDir(), "stepport.yaml")
	if err := os.WriteFile(config, []byte("httpclient:\n  baseURL: "+server.URL+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	suite := stepport.New(stepport.WithConfig(config))
	suite.Use(New())
	const feature = `Feature: Independent sources
Scenario: Capture while a named response is selected
  Given I name the next HTTP request "payment"
  When I send an HTTP request to "GET /payment"
  And I set the HTTP request headers
    | name            | value |
    | Accept-Encoding | gzip  |
  And I download "GET /receipt" within 200 encoded and 20 decoded bytes
  And I select the HTTP response for "payment"
  And I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"
  And I save the HTTP response header "ETag" as "validator"
  Then the HTTP download "decoded" SHA-256 should equal "${receiptDigest}"
  And the HTTP response header "ETag" should equal "${validator}"
  And the HTTP response header "ETag" should equal "\"v2\""
  And the HTTP response status should be 200
`
	var out bytes.Buffer
	status := godog.TestSuite{ScenarioInitializer: suite.Register, Options: &godog.Options{
		Output: &out, Format: "progress", NoColors: true, Strict: true, DefaultContext: t.Context(),
		FeatureContents: []godog.Feature{{Name: "results.feature", Contents: []byte(feature)}},
	}}.Run()
	if status != 0 || calls.Load() != 2 {
		t.Fatalf("expected one GET per source, got %d requests: %s", calls.Load(), &out)
	}
}
