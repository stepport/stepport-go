package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Serve a reversed journal on a fixed provider clock. The gap after the first
// reply is only 36 ms, but the two requests started 159 ms apart.
func retryProvider(t *testing.T, missingTiming bool) string {
	t.Helper()
	const first = "11111111-1111-4111-8111-111111111111"
	const second = "22222222-2222-4222-8222-222222222222"
	timing := `{"totalTime":2}`
	if missingTiming {
		timing = "null"
	}
	var mu sync.Mutex
	var mapping struct{ ID string }
	var reads, removals, firstDeleted, secondDeleted int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method + " " + r.URL.RequestURI() {
		case "POST /__admin/mappings":
			if mapping.ID != "" || json.NewDecoder(r.Body).Decode(&mapping) != nil || mapping.ID == "" {
				t.Error("expected one mapping with an ID")
			}
			w.WriteHeader(http.StatusCreated)
		case "GET /__admin/requests", "GET /__admin/requests?matchingStub=" + mapping.ID:
			reads++
			_, _ = fmt.Fprintf(w, `{"requestJournalDisabled":false,"meta":{"total":2},"requests":[
				{"id":%q,"wasMatched":true,"stubMapping":{"id":%q},
				 "request":{"method":"GET","url":"/private-path","loggedDate":1159},
				 "timing":%s,"response":{"status":200,"body":"private-reply"}},
				{"id":%q,"wasMatched":true,"stubMapping":{"id":%q},
				 "request":{"method":"GET","url":"/private-path","loggedDate":1000,
				 "headers":{"Authorization":"Bearer private-token"},"body":"private-body"},
				 "timing":{"totalTime":123},"response":{"status":503}}]}`,
				second, mapping.ID, timing, first, mapping.ID)
		case "DELETE /__admin/mappings/" + mapping.ID:
			removals++
		case "DELETE /__admin/requests/" + first:
			firstDeleted++
		case "DELETE /__admin/requests/" + second:
			secondDeleted++
		default:
			t.Error("unexpected request to retry provider")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(func() {
		server.Close()
		if mapping.ID == "" || reads != 2 || removals != 1 || firstDeleted != 1 || secondDeleted != 1 {
			t.Errorf("expected one observation and targeted cleanup, reads=%d deletes=%d/%d/%d",
				reads, removals, firstDeleted, secondDeleted)
		}
	})
	return server.URL
}

func TestRetryDetails(t *testing.T) {
	clearOverrides(t)
	const spacing = `attempt 2 should start at most "36ms" after the previous attempt started`
	for _, tc := range []struct {
		name, assertion, step, category, unit string
		expected, actual                      float64
	}{
		{"spacing", spacing, "httpmock.spacingMaximum", "mismatch", "ms", 36, 159},
		{"missing timing", spacing, "httpmock.spacingMaximum", "unavailable", "", 0, 0},
		{"wrong attempt", "attempt 3 should have recorded status 200", "httpmock.attemptStatus", "selection", "", 0, 0},
		{"count", "should have been called 3 times", "httpmock.count", "mismatch", "calls", 3, 2},
		{"numeric zero", "call count should equal 0", "httpmock.countExact", "mismatch", "calls", 0, 2},
	} {
		for _, format := range []string{"text", "junit"} {
			t.Run(tc.name+"/"+format, func(t *testing.T) {
				t.Chdir(t.TempDir())
				t.Setenv("PROVIDER_URL", retryProvider(t, tc.category == "unavailable"))
				writeFile(t, "stepport.yaml", `httpmock:
  providers:
    upstream: {type: wiremock, url: "${env.PROVIDER_URL}"}
  mocks:
    private-lookup:
      provider: upstream
      request: {method: GET, path: /private-path}
      response: {status: 200}
`)
				writeFile(t, "retry.feature", `Feature: private-feature
  Scenario: private-scenario
    Given the HTTP mock "private-lookup" is enabled
    Then the HTTP mock "private-lookup" `+tc.assertion+"\n")
				var out, diag strings.Builder
				code := run([]string{"run", "--details", "--format", format, "retry.feature"}, &out, &diag)
				if strings.Contains(out.String()+diag.String(), "private-") {
					t.Fatal("diagnostic or report disclosed private data")
				}
				line := strings.TrimSuffix(diag.String(), "\n")
				var detail map[string]any
				if code != 1 || strings.Contains(line, "\n") || json.Unmarshal([]byte(line), &detail) != nil {
					t.Fatalf("expected exit 1 and a single JSON diagnostic, got %d and %q", code, diag.String())
				}
				operation, _ := detail["operation"].(string)
				if detail["file"] != "retry.feature" || detail["line"] != float64(4) || operation == "" ||
					detail["step"] != tc.step || detail["category"] != tc.category {
					t.Fatalf("unexpected failure detail %s", line)
				}
				if tc.category != "mismatch" {
					for _, key := range []string{"expected", "actual"} {
						if _, present := detail[key]; present {
							t.Fatalf("%s includes %s without a measurement", tc.category, key)
						}
					}
				} else if detail["unit"] != tc.unit || detail["expected"] != tc.expected || detail["actual"] != tc.actual {
					t.Fatalf("unexpected measurement %s", line)
				}
				if format == "text" {
					if out.Len() != 0 {
						t.Error("failed run wrote to stdout")
					}
					return
				}
				cases := parseReport(t, out.String())
				var body struct {
					Failure string `xml:"testcase>failure"`
				}
				if len(cases) != 1 || len(cases[0].Outcome) != 1 || cases[0].Outcome[0].XMLName.Local != "failure" ||
					cases[0].Outcome[0].Message != line || xml.Unmarshal([]byte(out.String()), &body) != nil || body.Failure != line {
					t.Error("JUnit failure message and element text must match stderr")
				}
			})
		}
	}
}
