//go:build acceptance

package s3_test

import (
	"encoding/xml"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Godog writes the progress summary followed by JUnit for the same run.
// Keep both in memory so that verifying diagnostics never replays a write.
func (c *reportCase) verifyDiagnostics(t *testing.T, output, step, want string) {
	t.Helper()
	progress, document, ok := strings.Cut(output, xml.Header)
	var report struct {
		XMLName xml.Name `xml:"testsuites"`
		Cases   []struct {
			Status   string `xml:"status,attr"`
			Failures []struct {
				Message string `xml:"message,attr"`
			} `xml:"failure"`
		} `xml:"testsuite>testcase"`
	}
	if !ok || progress == "" || xml.Unmarshal([]byte(document), &report) != nil || len(report.Cases) != 1 {
		t.Fatal("expected progress and a single JUnit test case")
	}
	if regexp.MustCompile(`(?i)[0-9a-f]{64}|authorization|x-amz-|x-fixture-`).MatchString(output) {
		t.Fatal("report diagnostics exposed a digest, credential or header")
	}
	for id := range c.reports {
		if strings.Contains(output, id) {
			t.Fatal("report diagnostics exposed a report ID")
		}
	}
	for _, value := range []string{c.endpoint, c.fixture.prefix, c.prefix, c.bucket, c.id, sentinelID,
		transportMarker, `"count":`, "&#34;count&#34;:", os.Getenv("PEER_S3_ENDPOINT"), os.Getenv("PEER_S3_PREFIX"),
		os.Getenv("APP_URL"), os.Getenv("PLAYGROUND_TOKEN"), os.Getenv("S3_READER_SECRET"),
		os.Getenv("S3_SETUP_SECRET"), os.Getenv("S3_CLEANUP_SECRET")} {
		if value != "" && strings.Contains(output, value) {
			t.Fatal("report diagnostics exposed private data")
		}
	}
	tc := report.Cases[0]
	if want == "" {
		if tc.Status != "passed" || len(tc.Failures) != 0 {
			t.Error("expected a passing JUnit result")
		}
	} else if tc.Status != "failed" || len(tc.Failures) != 1 || tc.Failures[0].Message != "Step "+step+": "+want ||
		!strings.Contains(progress, "Error: "+want+"\n") {
		t.Errorf("expected controlled failure %q in progress and JUnit", want)
	}
}
