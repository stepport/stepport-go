package main

import (
	"strings"
	"testing"
)

func TestStepsDiscovery(t *testing.T) {
	t.Chdir(t.TempDir())
	search := func(args ...string) string {
		t.Helper()
		var out, diag strings.Builder
		code := run(append([]string{"steps"}, args...), &out, &diag)
		if code != 0 || diag.Len() != 0 || strings.Contains(out.String(), "private") {
			t.Fatalf("steps %v: exit %d, stderr %q", args, code, diag.String())
		}
		return out.String()
	}
	all := search()
	writeFile(t, "stepport.yaml", "httpclient: [private")
	t.Setenv("STEPPORT_HTTPCLIENT__BASEURL", "private")
	if all != search() || search("-h") != usage || search("--help") != usage {
		t.Fatal("expected stable offline listing and help")
	}

	guide, err := loadGuide()
	if err != nil {
		t.Fatal(err)
	}
	offset := 0
	for _, family := range guide.families {
		if family.Keywords == "" || family.Scope == "" {
			t.Errorf("missing author guidance for %s", family.ID)
		}
		for _, id := range family.Steps {
			line := "\n  " + id + "  "
			i := strings.Index(all[offset:], line)
			if i < 0 || strings.Count(all, line) != 1 {
				t.Fatalf("expected exactly one entry for %s in task order", id)
			}
			offset += i + len(line)
		}
	}
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"retry"}, []string{"httpmock.everyRequest", "httpmock.attemptStatus", "httpmock.spacingMaximum"}},
		{[]string{"RETRIES"}, []string{"httpmock.attemptStatus", "httpmock.spacingMinimum"}},
		{[]string{"response", "time"}, []string{"httpclient.elapsed", "httpclient.timeMaximum"}},
		{[]string{"sp-result-status"}, []string{"httpclient.status"}},
		{[]string{"sp-httpclient-status"}, []string{"httpclient.status"}},
		{[]string{"duplicate notifications"}, []string{"httpmock.windowExact", "full window", "minimum can pass early"}},
		{[]string{"--family", "arrival"}, []string{"httpmock.eventually", "immediately", "httpmock.never", "full window"}},
		{[]string{"--family", "count"}, []string{"httpmock.count", "once", "later duplicates"}},
		{[]string{"numeric", "count"}, []string{"httpmock.countExact"}},
		{[]string{"named", "status"}, []string{"httpclient.namedStatus"}},
		{[]string{"capture", "download"}, []string{"httpclient.downloadSaveHeader"}},
		{[]string{"sse", "event"}, []string{"httpclient.nextEvent", "httpclient.eventID", "httpclient.eventType", "httpclient.streamEvent"}},
		{[]string{"--id", "httpclient.headers"}, []string{"Pattern: I set", "Data Table", "| X-Channel | mobile |", "httpclient.query", "Related families: send"}},
		{[]string{"httpclient.sendInline"}, []string{"Negative example", "Doc String (json", "${customerId}", "zero amount"}},
		{[]string{"httpmock.enableInline"}, []string{"Negative example", "malformed JSON"}},
		{[]string{"httpclient.select"}, []string{"Argument: none", "without another send"}},
		{[]string{"httpclient.streamField"}, []string{"stay on the current record"}},
	} {
		out := search(tc.args...)
		for _, want := range tc.want {
			if !strings.Contains(out, want) {
				t.Errorf("steps %v: missing %q in %s", tc.args, want, out)
			}
		}
	}
	if search("duplicate", "notifications") != search("duplicate notifications") ||
		search("httpclient.status") != search("--id", "httpclient.status") ||
		strings.Contains(search("--family", "count"), "httpmock.eventually") {
		t.Fatal("inconsistent search, exact lookup or family filter")
	}
}

func TestStepsErrors(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"--id", "private-id"}, 1},
		{[]string{"--family", "private-family"}, 1},
		{[]string{"private-query"}, 1},
		{[]string{"--family"}, 2},
		{[]string{"--id", "httpclient.status", "private"}, 2},
		{[]string{"--private"}, 2},
		{[]string{"  "}, 2},
	} {
		var out, diag strings.Builder
		code := run(append([]string{"steps"}, tc.args...), &out, &diag)
		if code != tc.code || out.Len() != 0 || diag.Len() == 0 || strings.Contains(diag.String(), "private") {
			t.Errorf("unexpected response for %v: %d, %q, %q", tc.args, code, out.String(), diag.String())
		}
	}
	var diag strings.Builder
	if run([]string{"steps"}, failedOutput{}, &diag) != 1 || strings.Contains(diag.String(), "private") {
		t.Fatal("unsafe output failure")
	}
}
