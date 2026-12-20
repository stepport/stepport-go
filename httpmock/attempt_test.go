package httpmock

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

func TestAttemptOrder(t *testing.T) {
	at := func(start, end int64, position int) recordedAttempt {
		return recordedAttempt{start: start, end: end, timed: true, position: position, length: 2}
	}
	for _, tc := range []struct {
		name  string
		calls []recordedAttempt
		want  string
	}{
		{"singleton without timing", []recordedAttempt{{}}, ""},
		{"reverse journal", []recordedAttempt{at(4, 5, 0), at(1, 3, 0)}, ""},
		{"missing timing", []recordedAttempt{at(1, 3, 0), {}}, "unavailable"},
		{"tied", []recordedAttempt{at(3, 4, 0), at(1, 3, 0)}, "ambiguous"},
		{"overlap", []recordedAttempt{at(1, 4, 0), at(2, 5, 0)}, "ambiguous"},
		{"one event per state", []recordedAttempt{at(1, 4, 2), at(1, 3, 1)}, ""},
		{"overlapping states", []recordedAttempt{at(2, 3, 2), at(1, 4, 1)}, ""},
		{"duplicate final state", []recordedAttempt{at(1, 3, 2), at(1, 3, 2)}, "ambiguous"},
		{"partial chain", []recordedAttempt{at(1, 3, 1), at(2, 3, 0)}, "ambiguous"},
		{"contradictory evidence", []recordedAttempt{at(1, 2, 2), at(4, 5, 1)}, "conflicting"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := orderAttempts(tc.calls)
			if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted %q, got %v", tc.want, err)
			}
			if err == nil && len(tc.calls) > 1 && (tc.calls[0].start != 1 || tc.calls[0].position > 1) {
				t.Error("wrong first attempt")
			}
		})
	}
}

// Supply complete provider snapshots with values different from the
// configured replies. Each assertion must make just one read.
func TestAttemptSteps(t *testing.T) {
	dir := t.TempDir()
	for file, content := range map[string]string{
		"lookup.yaml": "path: /second\n",
		"reply.json":  `{"amount":371947}`,
		"wrong.json":  `{"amount":1}`,
		"plain.txt":   "PRIVATE",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const first = "11111111-1111-4111-8111-111111111111"
	const second = "22222222-2222-4222-8222-222222222222"
	const right = "33333333-3333-4333-8333-333333333333"
	event := func(mapping, path string, start int, response string) string {
		return fmt.Sprintf(`{"id":%q,"wasMatched":true,"stubMapping":{"id":%q},
		  "request":{"loggedDate":%d,"method":"GET","url":%q,"headers":{"Authorization":"PRIVATE"}},
		  "timing":{"totalTime":2},"responseDefinition":{"status":200},"response":%s}`, wireID(), mapping, start, path, response)
	}
	prior := event(first, "/first", 1, `{"status":503,"body":"PRIVATE"}`)
	reply := event(second, "/second", 4, `{"status":201,"headers":{"x-result":"ok","X-Tag":["one","two"],"X-Key":"PRIVATE"},"body":"{\"amount\":371947}"}`)
	receipt := event(right, "/receipt", 8, `{"status":204}`)
	fault := event(first, "/reset", 1, `{"status":200,"fault":"EMPTY_RESPONSE"}`)
	missing := event(first, "/first", 1, "null")
	short := event(first, "/first", 1, `{"status":200,"body":"PRI"}`)
	reversed := fullJournal(receipt, reply, prior)
	empty := strings.Replace(prior, `"method":`, `"bodyAsBase64":"","method":`, 1)
	utf8 := strings.Replace(reply, `"method":`, `"bodyAsBase64":"Y2Fmw6k=","method":`, 1)
	captured := fullJournal(utf8, empty)
	pending := strings.Replace(prior, `"totalTime":2`, `"addedDelay":100`, 1)
	const one = `the HTTP mock "lookup" attempt 1 `
	const two = `the HTTP mock "lookup" attempt 2 `
	const status = "should have recorded status "
	const order = `the HTTP mock "lookup" should have been called before HTTP mock `
	for _, tc := range []struct {
		name, step, snapshot, want string
	}{
		{"status", one + status + "503", reversed, ""},
		{"observed beats configured", one + status + "200", reversed, "got 503"},
		{"request", two + `request should match "lookup.yaml"`, reversed, ""},
		{"other request", one + `request should match "lookup.yaml"`, reversed, "did not match"},
		{"request without reply", two + `request should match "lookup.yaml"`, fullJournal(reply, missing), ""},
		{"response", two + `recorded body should match "reply.json"`, reversed, ""},
		{"text", one + `recorded body should match "plain.txt"`, reversed, ""},
		{"number redacted", two + `recorded body should match "wrong.json"`, reversed, "did not match"},
		{"truncated", one + `recorded body should match "plain.txt"`, fullJournal(short), "truncated"},
		{"header", two + `should have recorded header "X-Result" equal to "ok"`, reversed, ""},
		{"header redacted", two + `should have recorded header "X-Key" equal to "wrong"`, reversed, "one matching"},
		{"multiple values", two + `should have recorded header "X-Tag" equal to "one"`, reversed, "one matching"},
		{"missing headers", one + `should have recorded header "X-Tag" equal to "one"`, reversed, "headers unavailable"},
		{"no response", one + status + "200", fullJournal(reply, missing), "response unavailable"},
		{"fault", one + `should have recorded fault "emptyResponse"`, fullJournal(fault), ""},
		{"synthetic status", one + status + "200", fullJournal(fault), "unavailable for a recorded fault"},
		{"wrong fault", one + `should have recorded fault "connectionReset"`, fullJournal(fault), "fault mismatch"},
		{"zero", `the HTTP mock "lookup" attempt 0 ` + status + "201", "", "positive attempt"},
		{"out of bounds", two + status + "201", fullJournal(reply), "call count is 1"},
		{"bad status", two + status + "600", reversed, "100 to 599"},
		{"empty capture", one + "request body should be 0 bytes", captured, ""},
		{"multibyte capture", two + "request body should be 5 bytes", captured, ""},
		{"different attempts", one + "request body should be 5 bytes", captured, "got 0 bytes"},
		{"minimum capture", two + "request body should be at least 5 bytes", captured, ""},
		{"maximum capture", two + "request body should be at most 5 bytes", captured, ""},
		{"lower bound", two + "request body should be at least 6 bytes", captured, "at least 6 bytes, got 5 bytes"},
		{"upper bound", two + "request body should be at most 4 bytes", captured, "at most 4 bytes, got 5 bytes"},
		{"size overflow", one + "request body should be 9223372036854775808 bytes", captured, "nonnegative"},
		{"missing capture", one + "request body should be 0 bytes", reversed, "bytes unavailable"},
		{"text cannot prove multipart bytes", one + `multipart parts should match "lookup.yaml"`, reversed, "bytes unavailable"},
		{"in-flight service", one + `service time should be at least "1ms"`, fullJournal(pending), "timing unavailable"},
		{"interrupted service", one + `service time should be at most "3ms"`, fullJournal(fault), "timing unavailable"},
		{"service time", one + `service time should be at least "2ms"`, reversed, ""},
		{"upper service bound", one + `service time should be at most "2ms"`, reversed, ""},
		{"service too slow", one + `service time should be at most "1ms"`, reversed, "at most 1ms, got 2ms"},
		{"service too fast", one + `service time should be at least "3ms"`, reversed, "at least 3ms, got 2ms"},
		{"spacing", two + `should start at least "3ms" after the previous attempt started`, reversed, ""},
		{"upper spacing bound", two + `should start at most "3ms" after the previous attempt started`, reversed, ""},
		{"spacing too short", two + `should start at least "4ms" after the previous attempt started`, reversed, "at least 4ms, got 3ms"},
		{"spacing too long", two + `should start at most "2ms" after the previous attempt started`, reversed, "at most 2ms, got 3ms"},
		{"first has no spacing", one + `should start at least "0ms" after the previous attempt started`, reversed, "requires a previous"},
		{"interrupted previous", two + `should start at least "3ms" after the previous attempt started`, fullJournal(reply, fault), "previous reply"},
		{"missing reply", two + `should start at most "3ms" after the previous attempt started`, fullJournal(prior, event(second, "/", 4, "null")), "timing unavailable"},
		{"empty", one + status + "200", fullJournal(), "call count is 0"},
		{"no coverage", one + status + "200", "{}", "journal unavailable"},
		{"ordered", order + `"receipt"`, reversed, ""},
		{"same mock", order + `"lookup"`, "", "two distinct"},
		{"no calls", order + `"receipt"`, fullJournal(reply), "at least one"},
		{"independent clocks", order + `"foreign"`, "", "shared provider"},
		{"inactive", order + `"missing"`, "", "not enabled"},
		{"interleaved", order + `"receipt"`, fullJournal(prior, receipt, event(second, "/late", 12, "null")), "preceded"},
		{"overlap", order + `"receipt"`, fullJournal(prior, event(right, "/", 2, "null")), "ambiguous"},
		{"boundary", order + `"receipt"`, fullJournal(reply, event(right, "/", 6, "null")), "ambiguous"},
		{"incomplete interval", order + `"receipt"`, fullJournal(prior, event(right, "/", -1, "null")), "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads []string
			if tc.snapshot != "" {
				reads = append(reads, tc.snapshot)
			}
			server := journalServer(t, reads...)
			t.Setenv("MOCK_URL", string(server))
			s := suite(t, fmt.Sprintf("fixtures: %q\nassertions:\n  fixtures:\n    lookup.yaml: {allowExtraFields: true}\n%s", dir, settings))
			var report bytes.Buffer
			code := godog.TestSuite{
				ScenarioInitializer: func(sc *godog.ScenarioContext) {
					s.Register(sc)
					sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
						active := ctx.Value(activeKey{}).(activeMocks)
						active["lookup"] = wireStub{server: server, ids: []string{second, first},
							sizes: map[string]int{first: 7, second: len(`{"amount":371947}`)}}
						active["receipt"] = wireStub{server: server, ids: []string{right}}
						active["foreign"] = wireStub{server: server + "/other", ids: []string{right}}
						return ctx, nil
					})
				},
				Options: &godog.Options{
					Format: "progress", Output: &report, Strict: true, NoColors: true,
					FeatureContents: []godog.Feature{{Name: "attempt.feature", Contents: []byte("Feature: replies\nScenario: observe\n  Then " + tc.step + "\n")}},
				},
			}.Run()
			got := report.String()
			if (code == 0) != (tc.want == "") || !strings.Contains(got, tc.want) || strings.Contains(got, "PRIVATE") ||
				strings.Contains(got, "371947") || strings.Contains(got, "11111111-") {
				t.Fatalf("exit %d, expected %q, got %s", code, tc.want, got)
			}
		})
	}
}
