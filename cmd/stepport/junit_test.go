package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Decode the public XML independently of the CLI's own representation.
type reportedCase struct {
	Class   string `xml:"classname,attr"`
	Name    string `xml:"name,attr"`
	File    string `xml:"file,attr"`
	Line    int    `xml:"line,attr"`
	Time    string `xml:"time,attr"`
	Outcome []struct {
		XMLName xml.Name
		Message string `xml:"message,attr"`
	} `xml:",any"`
}

func readJUnitRun(t *testing.T, wantCode int, wantDiag string, args ...string) []reportedCase {
	t.Helper()
	var out, diag strings.Builder
	code := run(append([]string{"run", "--format", "junit"}, args...), &out, &diag)
	if code != wantCode || !strings.Contains(diag.String(), wantDiag) || (wantDiag == "" && diag.Len() != 0) {
		t.Fatalf("exit %d, stderr %q, want %d and %q", code, diag.String(), wantCode, wantDiag)
	}
	for _, s := range []string{"private-", "the HTTP response", "The service is up", "health.json", "I send an HTTP"} {
		if strings.Contains(out.String(), s) || strings.Contains(diag.String(), s) {
			t.Fatalf("report or diagnostic disclosed %q", s)
		}
	}
	return parseReport(t, out.String())
}

func parseReport(t *testing.T, output string) []reportedCase {
	t.Helper()
	var report struct {
		XMLName  xml.Name       `xml:"testsuite"`
		Name     string         `xml:"name,attr"`
		Tests    string         `xml:"tests,attr"`
		Failures string         `xml:"failures,attr"`
		Errors   string         `xml:"errors,attr"`
		Skipped  string         `xml:"skipped,attr"`
		Time     string         `xml:"time,attr"`
		Cases    []reportedCase `xml:"testcase"`
	}
	dec := xml.NewDecoder(strings.NewReader(strings.TrimSpace(output)))
	if err := dec.Decode(&report); err != nil {
		t.Fatal(err)
	}
	if _, err := dec.Token(); err != io.EOF {
		t.Fatal("unexpected output after the XML report")
	}
	checkTime := func(value string) {
		seconds, err := strconv.ParseFloat(value, 64)
		if err != nil || seconds < 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
			t.Errorf("invalid duration %q", value)
		}
	}
	checkTime(report.Time)
	counts := map[string]int{}
	for _, c := range report.Cases {
		checkTime(c.Time)
		if c.Class != "StepPort" || len(c.Outcome) > 1 {
			t.Fatalf("invalid case %+v", c)
		}
		for _, result := range c.Outcome {
			counts[result.XMLName.Local]++
		}
	}
	if report.Name != "StepPort" || report.Tests != strconv.Itoa(len(report.Cases)) ||
		report.Failures != strconv.Itoa(counts["failure"]) || report.Errors != strconv.Itoa(counts["error"]) ||
		report.Skipped != strconv.Itoa(counts["skipped"]) {
		t.Fatalf("inconsistent report %+v", report)
	}
	return report.Cases
}

func TestJUnitHealth(t *testing.T) {
	calls := serveHealth(t, http.StatusOK)
	cases := readJUnitRun(t, 0, "")
	if calls.Load() != 1 || len(cases) != 1 || len(cases[0].Outcome) != 0 || cases[0].File != "features/health.feature" ||
		cases[0].Name != "features/health.feature:3" || cases[0].Line != 3 {
		t.Fatalf("requests %d, cases %+v", calls.Load(), cases)
	}
}

func TestJUnitOutline(t *testing.T) {
	calls := serveHealth(t, http.StatusServiceUnavailable)
	path := filepath.Join(t.TempDir(), "service & customer's.feature")
	writeFile(t, path, `Feature: private-feature
  Background:
    Given I set the HTTP request headers
      | name          | value                |
      | Authorization | Bearer private-token |
    When I send an HTTP request to "health"
  Scenario: private-filtered
    Then the HTTP response status should be 200
  @private-selected
  Scenario Outline: private-scenario <status>
    Then the HTTP response status should be <status>
    Examples:
      | status |
      | 503    |
      | 200    |
      | 503    |
`)
	want := path + ":11: httpclient.status failed"
	cases := readJUnitRun(t, 1, want, "--tags", "@private-selected", path)
	if calls.Load() != 2 || len(cases) != 3 {
		t.Fatalf("requests %d, cases %+v", calls.Load(), cases)
	}
	for i, c := range cases {
		line := 14 + i
		if c.File != path || c.Line != line || c.Name != fmt.Sprintf("%s:%d", path, line) {
			t.Errorf("wrong location for example %d: %+v", i, c)
		}
	}
	failed, skipped := cases[1].Outcome, cases[2].Outcome
	if len(cases[0].Outcome) != 0 || len(failed) != 1 || failed[0].XMLName.Local != "failure" ||
		!strings.Contains(failed[0].Message, want) || len(skipped) != 1 || skipped[0].XMLName.Local != "skipped" {
		t.Fatalf("expected pass, failure and skip, got %+v", cases)
	}
}

func TestJUnitPreflight(t *testing.T) {
	calls := serveHealth(t, http.StatusOK)
	path := filepath.Join(t.TempDir(), "validation.feature")
	writeFile(t, path, `Feature: private-feature
  Scenario: First
    When I send an HTTP request to "health"
  Scenario: Second
    Then private-undefined
`)
	for _, tc := range []struct{ tags, diagnostic string }{
		{"~@expected-failure", "undefined step"},
		{"@private-missing", "no scenarios selected"},
	} {
		cases := readJUnitRun(t, 1, tc.diagnostic, "--tags", tc.tags, path)
		if calls.Load() != 0 || len(cases) != 1 || cases[0].Name != "validation" || len(cases[0].Outcome) != 1 ||
			cases[0].Outcome[0].XMLName.Local != "error" || cases[0].Outcome[0].Message == "" {
			t.Fatalf("requests %d, expected one validation error, got %+v", calls.Load(), cases)
		}
	}
}

func TestRunFormatAndOutputErrors(t *testing.T) {
	calls := serveHealth(t, http.StatusOK)
	var out, diag strings.Builder
	if code := run([]string{"run", "--format=unsupported"}, &out, &diag); code != 2 || calls.Load() != 0 || out.Len() != 0 {
		t.Fatalf("invalid format: exit %d, requests %d, output %q", code, calls.Load(), out.String())
	}
	diag.Reset()
	if code := run([]string{"run", "--format=text"}, &out, &diag); code != 0 || calls.Load() != 1 ||
		out.String() != "Passed 1 scenario, 3 steps.\n" || diag.Len() != 0 {
		t.Fatalf("text: exit %d, requests %d, output %q %q", code, calls.Load(), out.String(), diag.String())
	}
	code := run([]string{"run", "--format=junit"}, failedOutput{}, &diag)
	if code != 1 || calls.Load() != 2 || !strings.Contains(diag.String(), "cannot write JUnit") || strings.Contains(diag.String(), "private") {
		t.Fatalf("output failure: exit %d, requests %d, diagnostic %q", code, calls.Load(), diag.String())
	}
	diag.Reset()
	code = run([]string{"run", "--details", "--format=junit"}, failedOutput{}, &diag)
	if code != 1 || calls.Load() != 3 || !strings.Contains(diag.String(), `"output_failed":true`) || strings.Contains(diag.String(), "private") {
		t.Fatalf("detailed output failure: exit %d, requests %d, diagnostic %q", code, calls.Load(), diag.String())
	}
}

func TestJUnitCancelledBeforeStart(t *testing.T) {
	calls := serveHealth(t, http.StatusOK)
	selected, err := prepare("stepport.yaml", "", []string{"features"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	results, err := selected.execute(ctx)
	if err != context.Canceled || calls.Load() != 0 {
		t.Fatalf("requests %d, error %v", calls.Load(), err)
	}
	if !detailedError(selected, results, err).Cancelled {
		t.Fatal("missing cancellation in detailed report")
	}
	var report strings.Builder
	if err := writeJUnit(&report, selected, results, err); err != nil {
		t.Fatal(err)
	}
	cases := parseReport(t, report.String())
	if len(cases) != 2 || len(cases[0].Outcome) != 1 || cases[0].Outcome[0].XMLName.Local != "skipped" ||
		cases[1].Name != "execution" || len(cases[1].Outcome) != 1 || cases[1].Outcome[0].XMLName.Local != "error" {
		t.Fatalf("expected a skipped scenario and a runner error, got %+v", cases)
	}
}

func TestJUnitPaymentExample(t *testing.T) {
	want, err := os.ReadFile("../../spec/junit.xml")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir("../../acceptance")
	selected, err := prepare("", "@P01,@P02,@P03", []string{"features/authorization.feature"})
	if err != nil {
		t.Fatal(err)
	}
	// Fixed durations and a hypothetical failure make the report reproducible.
	results := []scenarioResult{
		{elapsed: 100 * time.Millisecond},
		{elapsed: 50 * time.Millisecond, stepFailure: "features/authorization.feature:22: httpclient.status failed"},
	}
	var out strings.Builder
	if err := writeJUnit(&out, selected, results, fmt.Errorf("private failure")); err != nil {
		t.Fatal(err)
	}
	if out.String() != strings.TrimSpace(strings.ReplaceAll(string(want), "\r\n", "\n")) {
		t.Fatalf("unexpected payment report: %s", out.String())
	}
}
