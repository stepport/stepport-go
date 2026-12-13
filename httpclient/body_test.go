package httpclient

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

func TestResponseBodies(t *testing.T) {
	t.Setenv("RECEIPT", "A & B")
	for _, tc := range []struct {
		name, media, body, file, fixture, diagnostic string
	}{
		{"YAML", "application/yaml; charset=utf-8", "id: 9007199254740993\ntext: '${unresolved}'", "body.json",
			`{"id":9007199254740993,"text":"$${unresolved}"}`, ""},
		{"YAML suffix", "application/vnd.test+yaml", "price: 0.10000000000000001", "body.yml", "price: 0.10000000000000001", ""},
		{"invalid YAML", "text/yaml", "private: 1\nprivate: 2", "body.yaml", "id: 1", "invalid HTTP response YAML"},
		{"JSON default", "text/plain", "id: private", "body.yaml", "id: 1", "invalid HTTP response JSON"},
		{"XML", "application/xml", "<note>A &amp; B</note>", "body.xml", "<note>${env.RECEIPT}</note>", ""},
		{"invalid XML", "application/xml", "<broken>", "body.xml", "<note/>", "invalid XML"},
		{"text", "text/plain", "A & B\n", "body.txt", "${env.RECEIPT}\n", ""},
		{"text whitespace", "text/plain", "private\n", "body.text", "private", "text mismatch"},
		{"invalid text", "text/plain", "private\xff", "body.txt", "", "invalid UTF-8"},
		{"unknown", "text/plain", "private", "body.bin", "", "response fixture"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tc.media)
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			dir := t.TempDir()
			cfg := fmt.Sprintf(`fixtures: %q
httpclient:
  baseURL: %s
  endpoints:
    read: {method: GET, path: /}
`, dir, server.URL)
			for name, contents := range map[string]string{"stepport.yaml": cfg, tc.file: tc.fixture} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			suite := stepport.New(stepport.WithConfig(filepath.Join(dir, "stepport.yaml")))
			suite.Use(New())
			feature := fmt.Sprintf(`Feature: Bodies
Scenario: Compare response
  When I send an HTTP request to "read"
  Then the HTTP response body should match "%s"
`, tc.file)
			if tc.name == "YAML" {
				feature += `  And the HTTP response field "$.text" should equal "$${unresolved}"`
			}
			var out bytes.Buffer
			runner := godog.TestSuite{
				ScenarioInitializer: suite.Register,
				Options: &godog.Options{Strict: true, Concurrency: 1, NoColors: true, Format: "progress", Output: &out,
					FeatureContents: []godog.Feature{{Name: "body.feature", Contents: []byte(feature)}}},
			}
			code := runner.Run()
			if strings.Contains(out.String(), "private") {
				t.Fatal("diagnostic exposed body data")
			}
			if (code == 0) != (tc.diagnostic == "") || !strings.Contains(out.String(), tc.diagnostic) {
				t.Fatalf("expected %q, got %d: %s", tc.diagnostic, code, &out)
			}
		})
	}
}
