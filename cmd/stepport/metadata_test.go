package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResponseMetadataCLI(t *testing.T) {
	clearOverrides(t)
	t.Chdir(t.TempDir())
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Proof") != "" {
			t.Error("cross-origin credential leak")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer peer.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.URL.Path == "/anonymous") != (r.Header.Get("Authorization") == "") {
			t.Error("one-shot header removal was not respected")
		}
		h := w.Header()
		h.Set("Authorization", "private-secret")
		h.Set("X-Empty", "")
		h.Add("X-Proof", "private-first")
		h.Add("X-Proof", "private-second")
		h.Add("Set-Cookie", "id=private-session; Domain=example.test; Path=/a; Secure; HttpOnly; SameSite=Strict; Expires=Wed, 09 Jun 2027 10:18:14 GMT")
		h.Add("Set-Cookie", "other=private-value; Path=/b")
		if r.URL.Path == "/duplicates" {
			h.Add("Set-Cookie", "id=private-duplicate; Path=/b")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	t.Setenv("BASE", server.URL)
	t.Setenv("PEER", peer.URL)
	writeFile(t, "stepport.yaml", `httpclient:
  baseURL: "${env.BASE}"
  headers: {Authorization: "private-default"}
`)
	const start = `When I send an HTTP request to "GET /regular"
`
	for _, tc := range []struct{ name, steps, fail string }{
		{"named exchange", `Given I name the next HTTP request "named"
And I remove the HTTP request header "Authorization"
When I send an HTTP request to "GET /anonymous"
And I send an HTTP request to "GET /regular"
And I select the HTTP response for "named"
Then the HTTP response header "X-Empty" value count should be 1
And the HTTP response header "X-Missing" value count should be 0
And the HTTP response header "Set-Cookie" value count should be 2
And the HTTP response header "X-Proof" value 2 should equal "private-second"
And the HTTP response cookie "id" attribute "Domain" should equal "example.test"
And the HTTP response cookie "id" attribute "Expires" should equal "2027-06-09T10:18:14Z"
And the HTTP response cookie "id" attribute "Path" should equal "/a"
And I save the HTTP response header "authorization" as "credential"
When I send an HTTP request to "GET ${env.PEER}/public"
Then the HTTP response status should be 204`, ""},
		{"missing", start + `And I save the HTTP response header "ETag" as "validator"`, "httpclient.saveHeader"},
		{"ambiguous", start + `And I save the HTTP response header "X-Proof" as "opaque"`, "httpclient.saveHeader"},
		{"out of range", start + `Then the HTTP response header "X-Proof" value 0 should equal "private-first"`, "httpclient.headerAt"},
		{"duplicate", `When I send an HTTP request to "GET /duplicates"
Then the HTTP response cookie "id" attribute "Path" should equal "/a"`, "httpclient.cookieAttribute"},
		{"cookie mismatch", start + `Then the HTTP response cookie "id" attribute "Path" should equal "private-wrong"`, "httpclient.cookieAttribute"},
		{"count mismatch", start + `Then the HTTP response header "X-Empty" value count should be 0`, "httpclient.headerCount"},
		{"unchanged", start + `And I save the HTTP response header "Authorization" as "credential"
Then the HTTP response header "Authorization" should differ from "${credential}"`, "httpclient.headerDifferent"},
		{"contract missing", start + `Then the HTTP response should match operation "private-operation" in "private-contract.json"`, "httpclient.contract"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, "metadata.feature", "Feature: Metadata\nScenario: Fields\n"+tc.steps+"\n")
			want := 0
			if tc.fail != "" {
				want = 1
			}
			cases := readJUnitRun(t, want, tc.fail, "metadata.feature")
			if len(cases) != 1 || len(cases[0].Outcome) != want {
				t.Error("incorrect JUnit result")
			}
			var out, diag strings.Builder
			if run([]string{"run", "metadata.feature"}, &out, &diag) != want || strings.Contains(out.String()+diag.String(), "private-") || !strings.Contains(diag.String(), tc.fail) {
				t.Error("incorrect or unsafe CLI diagnostic")
			}
		})
	}
}
