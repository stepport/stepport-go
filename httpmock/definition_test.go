package httpmock

import (
	"bytes"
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
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/fixture"
)

func TestDefinitionValidation(t *testing.T) {
	const prefix = "httpmock:\n  providers: {bank: {type: wiremock, url: 'http://localhost'}}\n  mocks:\n    sample: "
	const start = "{provider: bank, request: {method: POST, path: /pay"
	for _, tc := range []struct{ definition, want string }{
		{"{file: mock.yaml, provider: bank}", "file:"},
		{"{file: ''}", "file:"},
		{"{provider: bank, request: null}", "unexpected null"},
		{"{provider: bank, request: 5}", "expected an object"},
		{start + ", typo: abc}}", "unknown field"},
		{start + ", json: null}}", "non-null"},
		{start + ", json: {}, bodyText: ok}}", "without bodyText"},
		{start + ", bodyText: 42}}", "bodyText"},
		{start + ", query: []}}", "query"},
		{start + ", query: {limit: 1}}}", "named string"},
		{start + ", headers: {X-A: abc, x-a: def}}}", "duplicate name"},
		{start + ", headers: {X-A: \"a\\r\\nb\"}}}", "invalid name or value"},
		{start + ", cookies: {locale: 'pt;bad'}}}", "invalid name or value"},
		{strings.Replace(start, "POST", "any", 1) + "}}", "request.method"},
		{start + "}, responses: []}", "nonempty"},
		{start + "}, responses: [{status: 200}, {status: 900}]}", "responses[1].status"},
		{start + "}, response: {}, responses: []}", "either response or responses"},
		{start + "}, response: {status: 200, fault: emptyResponse}}", "only delay"},
		{start + "}, response: {fault: typo}}", "fault:"},
		{start + "}, response: {status: 200, delay: 10us}}", "delay:"},
		{start + "}, response: {status: 200, delay: 700h}}", "delay:"},
		{start + "}, response: {status: 200, headers: {Content-Length: '0'}}}", "transport-managed"},
		{start + "}, response: {status: 200, cookies: {x: 1}}}", "cookies:"},
		{start + "}, response: {status: 200, headers: {x: 1}}}", "headers:"},
		{start + "}, response: {status: 200, bodyFile: ''}}", "bodyFile:"},
		{start + "}, response: {status: 200, bodyText: 0}}", "bodyText:"},
		{start + "}, response: {status: 200, json: null, bodyFile: a.txt}}", "only one"},
	} {
		if err := suite(t, prefix+tc.definition).Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("expected %q for %s, got %v", tc.want, tc.definition, err)
		}
	}
}

func TestDefinitionSources(t *testing.T) {
	const template = `provider: bank
request:
  method: POST
  path: "/probe/%20/${env.SEGMENT}"
  cookies: {locale: pt}
  headers: {X-Order: "${env.SEGMENT}"}
  query: {ref: "${env.SEGMENT}"}
  bodyText: "${env.INPUT}"
responses:
  - {fault: connectionReset, delay: 10ms}
  - {status: 201, cookies: {z: last, a: first}, json: {amount: 9007199254740993, name: "${env.INPUT}"}}
  - {status: 200, json: null}
`
	t.Setenv("SEGMENT", "a/b?c")
	t.Setenv("INPUT", "${missing}")
	value, err := fixture.DecodeYAML([]byte(template))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte(template), 0600); err != nil {
		t.Fatal(err)
	}
	cat := catalogue{providers: map[string]provider{"bank": wiremock("http://localhost")}, fixtures: dir,
		definitions: map[string]map[string]any{"configured": value.(map[string]any), "file": {"file": "probe.yaml"}}}
	for _, name := range []string{"configured", "file", "inline"} {
		args := stepport.Arguments{Values: []string{name}}
		src := configured
		if name == "inline" {
			src = inlineDefinition
			args.DocString = &godog.DocString{MediaType: "yaml", Content: template}
		}
		d, err := cat.resolve(new(stepport.Scenario), src, args)
		if err != nil {
			t.Fatal(err)
		}
		r := d.route
		if r.Path != "/probe/%20/a%2Fb%3Fc" || r.Query["ref"] != "a/b?c" || r.Cookies["locale"] != "pt" || r.Headers["X-Order"] != "a/b?c" || *r.BodyText != "${missing}" {
			t.Errorf("%s: unexpected route %+v", name, r)
		}
		if len(d.replies) != 3 || d.replies[0].Fault != "connectionReset" || d.replies[0].Delay != 10*time.Millisecond || *d.replies[2].Body != "null" {
			t.Fatalf("%s: invalid sequence %+v", name, d.replies)
		}
		response := d.replies[1]
		if response.Headers.Get("Content-Type") != "application/json" || !slices.Equal(response.Headers.Values("Set-Cookie"), []string{"a=first", "z=last"}) || *response.Body != `{"amount":9007199254740993,"name":"${missing}"}` {
			t.Errorf("%s: unexpected response %+v", name, response)
		}
	}
}

func TestEnableValidatesBeforeInstalling(t *testing.T) {
	var created, removed atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "POST":
			created.Add(1)
			var m struct {
				Response struct {
					Body    string
					Headers http.Header
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&m); err != nil || m.Response.Body != "receipt\n" || m.Response.Headers.Get("Content-Type") != "text/custom" {
				t.Errorf("unexpected response %+v: %v", m, err)
			}
		case "DELETE":
			removed.Add(1)
		case "GET":
			writeAdminResponse(t, w, `{"requests":[]}`)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	for file, data := range map[string]string{"receipt.txt": "receipt\n", "invalid.yaml": "[]", "nested.json": `{"file":"other.yaml"}`} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	yaml := fmt.Sprintf(`fixtures: %q
httpmock:
  providers: {bank: {type: wiremock, url: %q}}
  mocks:
    request: {provider: bank, request: {method: GET, path: /receipt}}
    file: {provider: bank, request: {method: GET, path: /receipt}, response: {status: 200, bodyFile: receipt.txt, headers: {Content-Type: text/custom}}}
    unsafe: {provider: bank, request: {method: GET, path: /receipt}, responses: [{status: 204}, {status: 200, bodyFile: ../other.txt}]}
    missing: {file: missing.yaml}
    invalid: {file: invalid.yaml}
    nested: {file: nested.json}
    badPath: {provider: bank, request: {method: GET, path: "/${unknown}"}}
    badQuery: {provider: bank, request: {method: GET, path: /ok, query: {x: "${unknown}"}}}
    badBody: {provider: bank, request: {method: GET, path: /ok}, response: {status: 200, json: "${unknown}"}}
`, dir, srv.URL)
	s := suite(t, yaml)
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	const doc = "\n      \"\"\"json\n      {\"status\":200,\"headers\":{\"Content-Type\":\"text/custom\"},\"bodyFile\":\"receipt.txt\"}\n      \"\"\""
	for _, tc := range []struct {
		step, want string
		calls      int32
	}{
		{`"request" is enabled`, "missing response", 0},
		{`"request" is enabled with response` + doc, "", 1},
		{`"request" is enabled`, "missing response", 0},
		{`"request" is enabled with response`, "Doc String", 0},
		{`"request" is enabled with definition` + doc, "shadow", 0},
		{`"file" is enabled with response` + doc, "without a configured response", 0},
		{`"file" is enabled` + doc, "unexpected argument", 0},
		{`"file" is enabled`, "", 1},
		{`"file" is enabled
    And the HTTP mock "file" is enabled`, "already enabled", 1},
		{`"unsafe" is enabled`, "relative to the fixture directory", 0},
		{`"missing" is enabled`, "missing.yaml", 0},
		{`"invalid" is enabled`, "definition object", 0},
		{`"nested" is enabled`, "standalone", 0},
		{`"absent" is enabled`, "unknown HTTP mock", 0},
		{`"badPath" is enabled`, "unknown", 0},
		{`"badQuery" is enabled`, "unknown", 0},
		{`"badBody" is enabled`, "unknown", 0},
		{`"probe" is enabled with definition
      """json
      {"bad":
      """`, "Doc String", 0},
	} {
		var report bytes.Buffer
		feature := "Feature: validate\n  Scenario: mock\n    Given the HTTP mock " + tc.step + "\n"
		status := godog.TestSuite{ScenarioInitializer: s.Register, Options: &godog.Options{
			Format: "progress", Output: &report, Strict: true, NoColors: true,
			FeatureContents: []godog.Feature{{Name: "enable.feature", Contents: []byte(feature)}},
		}}.Run()
		add, del := created.Swap(0), removed.Swap(0)
		if add != tc.calls || del != tc.calls || (status == 0) != (tc.want == "") || !strings.Contains(report.String(), tc.want) {
			t.Errorf("%s: created %d removed %d expected %q, got %s", tc.step, add, del, tc.want, &report)
		}
	}
}
