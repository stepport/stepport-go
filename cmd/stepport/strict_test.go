package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func strictRun(t *testing.T, code int, want string, args ...string) string {
	t.Helper()
	var out, diag strings.Builder
	got := run(args, &out, &diag)
	if got != code || !strings.Contains(out.String()+diag.String(), want) || code != 0 && out.Len() != 0 {
		t.Fatalf("%v got %d, stdout %q, stderr %q, want %d containing %q", args, got, out.String(), diag.String(), code, want)
	}
	if strings.Contains(out.String()+diag.String(), "PRIVATE") {
		t.Fatal("a literal, scenario name or configuration secret escaped")
	}
	return diag.String()
}

func TestStrictOfflineCorpus(t *testing.T) {
	clearOverrides(t)
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	t.Cleanup(func() {
		server.Close()
		if requests.Load() != 0 {
			t.Error("offline validation contacted a service or provider")
		}
	})
	for _, key := range []string{"EXAMPLE_URL", "APP_URL", "CUSTOMER_URL", "BANK_URL", "NOTIFICATION_URL"} {
		t.Setenv(key, server.URL)
	}
	t.Setenv("PLAYGROUND_TOKEN", "PRIVATE")
	t.Setenv("INVALID_TOKEN", "PRIVATE")
	t.Run("health", func(t *testing.T) {
		t.Chdir("../../examples/http")
		if diag := strictRun(t, 0, "Checked 1 scenario, 3 steps.", "check", "--strict"); diag != "" {
			t.Fatal(diag)
		}
	})
	t.Chdir("../../acceptance")
	strictRun(t, 0, "Checked 68 scenarios, 850 steps.", "check", "--strict", "--tags", "~@expected-failure && ~@needs-notifications")
	strictRun(t, 0, "Checked 3 scenarios, 18 steps.", "check", "--strict", "../examples/payments/counts.feature")
	strictRun(t, 0, "Checked 4 scenarios, 66 steps.", "check", "--strict", "--config", "notifications.yaml", "--tags", "@needs-notifications")
	strictRun(t, 0, "Checked 3 scenarios, 11 steps.", "check", "--tags", "@P25,@P26,@P27")
	strictRun(t, 1, "diagnostics.feature:6: httpclient.sendFile: cannot read", "check", "--strict", "--tags", "@P25")
	strictRun(t, 0, "Checked 2 scenarios, 10 steps.", "check", "--strict", "--tags", "@P26,@P27")
}

const strictConfig = `fixtures: fixtures
httpclient:
  baseURL: http://localhost:9090
  endpoints:
    health: {method: GET, path: /health}
    item: {method: GET, path: '/items/${itemId}'}
httpmock:
  providers:
    bank: {type: wiremock, url: http://localhost:9091}
  mocks:
    probe:
      provider: bank
      request: {method: GET, path: /probe}
      response: {status: 200}
    missing: {file: PRIVATE.yaml}
`

func strictProject(t *testing.T) {
	t.Helper()
	clearOverrides(t)
	t.Chdir(t.TempDir())
	if err := os.Mkdir("fixtures", 0700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "stepport.yaml", strictConfig)
	writeFile(t, "fixtures/ok.json", `{"value":1}`)
}

func TestStrictSelectedOutlineAndIsolation(t *testing.T) {
	strictProject(t)
	writeFile(t, "input.feature", `Feature: PRIVATE
  Background:
    Given the HTTP mock "probe" is enabled
    And I generate a UUID as "itemId"
  @valid
  Scenario: PRIVATE
    When I send an HTTP request to "item"
    Then the HTTP mock "probe" should have been called once
  @invalid
  Scenario Outline: PRIVATE
    When I send an HTTP request to "<target>"
    Then the HTTP response status should be 200
    Examples:
      | target  |
      | health  |
      | PRIVATE |
`)
	strictRun(t, 0, "Checked 1 scenario, 4 steps.", "check", "--strict", "--tags", "@valid", "input.feature")
	strictRun(t, 1, "input.feature:11 (Examples row 16): httpclient.send: unknown HTTP endpoint", "check", "--strict", "input.feature")
	writeFile(t, "input.feature", `Feature: PRIVATE
  Scenario: one
    Given I generate a UUID as "itemId"
  Scenario: two
    When I send an HTTP request to "item"
`)
	strictRun(t, 1, "input.feature:5: httpclient.send: check the placeholder", "check", "--strict", "input.feature")
}

func TestStrictRuntimeValues(t *testing.T) {
	strictProject(t)
	writeFile(t, "input.feature", `Feature: PRIVATE
  Scenario: PRIVATE
    Given I set the HTTP request headers
      | name | value |
      | X-A  | ${env.PRIVATE_MISSING} |
      | X-B  | ${PRIVATE()} |
      | X-C  | $${escaped} |
    When I send an HTTP request to "GET /health"
    And I save the HTTP response field "$.id" as "itemId"
    And I send an HTTP request to "item"
    And I send an HTTP request to "GET ${env.PRIVATE_URL}/ok" using "${env.PRIVATE_FILE}"
    Then the HTTP response field "$.id" should equal "${itemId.child}"
`)
	diag := strictRun(t, 0, "Checked 1 scenario, 6 steps.", "check", "--strict", "input.feature")
	if strings.Count(diag, "deferred:") != 5 {
		t.Fatalf("unexpected deferred checks %q", diag)
	}
}

func TestStrictPendingRequestOptions(t *testing.T) {
	strictProject(t)
	writeFile(t, "stepport.yaml", strings.Replace(strictConfig, "  endpoints:", "  headers: {X-Trace: '${PRIVATE}'}\n  endpoints:", 1))
	const prefix = "Feature: Options\n  Scenario: Check\n    "
	const send = `When I send an HTTP request to "health"`
	const remove = "Given I remove the HTTP request header \"x-trace\"\n    "
	const headers = "Given I set the HTTP request headers\n      | name | value |\n      | x-trace | abc |\n    "
	const query = "Given I set the HTTP request query parameters\n      | name | value |\n      | filter | abc |\n    "
	const group = "When I send concurrent HTTP requests\n      \"\"\"yaml\n      - {name: a, target: health}\n      - {name: b, target: health}\n      \"\"\""
	const poll = `When I poll the HTTP Location until "$.state" changes from "queued" to "done" within "1s"`
	for _, tc := range []struct {
		steps string
		code  int
		want  string
	}{
		{send, 1, "define its scenario value"},
		{remove + send, 0, "Checked"},
		{headers + send, 0, "Checked"},
		{remove + send + "\n    " + send, 1, "define its scenario value"},
		{`When I send an HTTP request to "GET https://other.test/health"`, 0, "Checked"},
		{headers + group, 1, "set request options inside"},
		{query + group, 1, "set request options inside"},
		{remove + send + "\n    " + query + poll, 1, "pending query"},
	} {
		writeFile(t, "input.feature", prefix+tc.steps+"\n")
		strictRun(t, tc.code, tc.want, "check", "--strict", "input.feature")
	}
}

func TestStrictNamedAttemptRequiresACompletedResponse(t *testing.T) {
	strictProject(t)
	const attempt = `Feature: Retry
  Scenario: Missing headers
    Given I name the next HTTP request "first"
    When I attempt an HTTP request to "health" with timeout "500ms"
    Then the HTTP attempt should fail with "timeout" during "before headers"
`
	const selectStep = "    Then I select the HTTP response for \"first\"\n"
	writeFile(t, "input.feature", attempt+selectStep)
	strictRun(t, 1, "name and send", "check", "--strict", "input.feature")
	writeFile(t, "input.feature", attempt+`    Given I name the next HTTP request "first"
    When I send an HTTP request to "health"
`+selectStep)
	strictRun(t, 0, "Checked 1 scenario, 6 steps.", "check", "--strict", "input.feature")
}

func TestStrictLiteralLimitsAndReferences(t *testing.T) {
	strictProject(t)
	for _, tc := range []struct{ step, want string }{
		{`the HTTP mock "probe" should have been called 0 times`, "should not have been called"},
		{`the HTTP mock "probe" should have been called 1 times`, "should have been called once"},
		{`the HTTP mock "probe" call count should equal 18446744073709551616`, "out of range"},
		{`the HTTP response status for "PRIVATE" should be 200`, "before checking its status by name"},
		{`the HTTP response status for "PRIVATE" should be 600`, "100 to 599"},
		{`I save the HTTP download header "X" as "PRIVATE"`, "complete a download"},
		{`the HTTP mock "probe" should have been called 2 times`, "enable the HTTP mock"},
		{`the HTTP mock "PRIVATE" is enabled`, "unknown HTTP mock"},
		{`the HTTP mock "missing" is enabled`, "cannot read"},
		{`the HTTP provider "bank" should have received no requests`, "start observing"},
		{`the HTTP mock "probe" attempt 0 should have recorded status 201`, "positive HTTP mock attempt"},
		{`the HTTP mock "probe" attempt 1 should have recorded status 600`, "100 to 599"},
		{`the HTTP response status should be 99`, "100 to 599"},
		{`the HTTP response status should be 200`, "send a request"},
		{`the HTTP response header "PRIVATE" value 0 should equal "x"`, "start at one"},
		{`I select the HTTP response for "PRIVATE"`, "name and send"},
		{`I send an HTTP request to "GET /${PRIVATE}"`, "define its scenario value"},
		{`I send an HTTP request to "health" using "../PRIVATE.json"`, "cannot read"},
		{`I send an HTTP request to "health" using "PRIVATE.json"`, "cannot read"},
		{`I send an HTTP request to "https://PRIVATE.test"`, "unknown HTTP endpoint"},
		{`I attempt an HTTP request to "health" with timeout "0s"`, "positive duration"},
		{`I attempt an HTTP request to "health" and cancel after 0 body bytes`, "1 to 1048576"},
		{`I download "health" within 67108865 decoded bytes`, "0 to 67108864"},
		{`I check HTTP pages from "health" against "ok.json" within "61s"`, "exceeds"},
		{`the HTTP attempt should finish within "2s"`, "explicit HTTP attempt"},
		{`I cancel HTTP stream "PRIVATE"`, "open the named HTTP stream"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			writeFile(t, "input.feature", "Feature: PRIVATE\n  Scenario: PRIVATE\n    Given "+tc.step+"\n")
			strictRun(t, 0, "Checked 1 scenario, 1 step.", "check", "input.feature")
			strictRun(t, 1, tc.want, "check", "--strict", "input.feature")
		})
	}
}

func TestStrictFixtureRoot(t *testing.T) {
	strictProject(t)
	writeFile(t, "stepport.yaml", strings.Replace(strictConfig, "fixtures: fixtures", "fixtures: absent", 1))
	t.Setenv("STEPPORT_FIXTURES", "fixtures")
	writeFile(t, "input.feature", `Feature: PRIVATE
  Scenario: PRIVATE
    When I send an HTTP request to "GET https://example.test/test" using "ok.json"
`)
	strictRun(t, 0, "Checked 1 scenario, 1 step.", "check", "--strict", "input.feature")
	writeFile(t, "PRIVATE.json", "{}")
	if err := os.Symlink(filepath.Join("..", "PRIVATE.json"), "fixtures/escape.json"); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(os.DevNull, "fixtures/device.txt"); err != nil {
		t.Skip(err)
	}
	for _, name := range []string{"escape.json", "device.txt"} {
		writeFile(t, "input.feature", "Feature: PRIVATE\n  Scenario: PRIVATE\n    When I send an HTTP request to \"health\" using \""+name+"\"\n")
		strictRun(t, 1, "cannot read", "check", "--strict", "input.feature")
	}
}

func TestStrictIndirectFiles(t *testing.T) {
	strictProject(t)
	for _, step := range []string{
		`Given the HTTP mock "ad-hoc" is enabled with definition
      """yaml
      provider: bank
      request: {method: POST, path: /test}
      responses:
        - {status: 500}
        - {status: 200, bodyFile: PRIVATE.json}
      """`,
		`When I send concurrent HTTP requests
      """yaml
      - {name: first, target: health}
      - {name: second, target: health, file: PRIVATE.json}
      """`,
		`When I send a multipart form to "POST /items"
      | name | type       | value | file        |
      | demo | text/plain |       | PRIVATE.txt |`,
	} {
		writeFile(t, "input.feature", "Feature: PRIVATE\n  Scenario: PRIVATE\n    "+step+"\n")
		strictRun(t, 1, "cannot read", "check", "--strict", "input.feature")
	}
}

func TestStrictResultSelection(t *testing.T) {
	strictProject(t)
	const setup = `Feature: Selection
  Scenario: Keep results separate
    Given I name the next HTTP request "saved"
    When I send an HTTP request to "health"
    And I download "health" within 128 decoded bytes
    Then I save the HTTP download header "X-Digest" as "digest"
    And the HTTP download "decoded" SHA-256 should equal "${digest}"
    And the HTTP response status for "saved" should be 200
`
	const open = `    When I open HTTP stream "events" to "health"
      | name   | value |
      | format | sse   |
`
	const read = "    When I read the next SSE event from HTTP stream \"events\"\n"
	const check = "    Then HTTP stream \"events\" event ID should equal \"first\"\n"
	for _, tc := range []struct {
		steps string
		code  int
		want  string
	}{
		{"    Then the HTTP response status should be 200\n", 1, "send a request or select"},
		{open + check, 1, "read an SSE event"},
		{open + read + check + check, 0, "Checked 1 scenario, 10 steps."},
		{strings.Replace(open, "sse", "ndjson", 1) + read, 1, "next NDJSON record"},
		{open + read + "    When I cancel HTTP stream \"events\"\n" + check, 1, "open the named"},
	} {
		writeFile(t, "input.feature", setup+tc.steps)
		strictRun(t, tc.code, tc.want, "check", "--strict", "input.feature")
	}
}

func TestStrictTemplatesAndSensitiveConfiguration(t *testing.T) {
	strictProject(t)
	writeFile(t, "fixtures/template.json", `{"id":"\u0024{PRIVATE}"}`)
	writeFile(t, "input.feature", `Feature: PRIVATE
  Scenario: PRIVATE
    When I send an HTTP request to "health" with body
      """yaml
      greeting: hello # ${PRIVATE}
      """
    When I send an HTTP request to "health" using "template.json"
`)
	strictRun(t, 1, "input.feature:7: httpclient.sendFile: check the placeholder", "check", "--strict", "input.feature")
	writeFile(t, "stepport.yaml", "httpclient: {headers: {Authorization: PRIVATE}, PRIVATE: invalid}")
	strictRun(t, 1, "configuration: check", "check", "--strict", "input.feature")
}
