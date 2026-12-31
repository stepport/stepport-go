package main

import (
	"strings"
	"testing"
)

func TestS3MatchChecks(t *testing.T) {
	const match = `the S3 object "report" should match "report.json"`
	t.Run("immediate", func(t *testing.T) {
		checkS3Match(t, "s3.match", match)
	})
	t.Run("bounded", func(t *testing.T) {
		checkS3Match(t, "s3.waitMatch", match+` within "3s"`)
	})
}

func checkS3Match(t *testing.T, id, step string) {
	strictProject(t)
	const descriptor = `{"contentType":"application/json","metadata":{"id":"${id}"},"lengthFrom":"length.txt","json":"body.json"}`
	const body = `{"id":"${id}","count":"#{number}"}`
	feature := func(text string) {
		t.Helper()
		writeFile(t, "report.feature", "Feature: PRIVATE\n  Scenario: PRIVATE\n    Given I generate a UUID as \"id\"\n    Then "+text+"\n")
	}
	check := func(code int, want string) {
		t.Helper()
		strictRun(t, code, want, "check", "--catalogue", "s3", "report.feature")
		strictRun(t, code, want, "check", "--strict", "--catalogue=s3", "report.feature")
	}
	writeFile(t, "fixtures/report.json", descriptor)
	writeFile(t, "fixtures/body.json", body)
	writeFile(t, "fixtures/length.txt", `{"id":"${id}","count":0}`)
	feature(step)
	check(0, id+": deferred:")
	const digest = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	for _, field := range []string{`"sha256":"` + digest + `"`, `"sha256From":"length.txt"`} {
		writeFile(t, "fixtures/report.json", strings.TrimSuffix(descriptor, "}")+","+field+"}")
		check(0, id+": deferred:")
	}
	for _, tc := range []struct{ field, want string }{
		{`"sha256":"` + strings.ToUpper(digest) + `"`, "S3 SHA-256 digest"},
		{`"sha256":"${PRIVATE}"`, "S3 SHA-256 digest"},
		{`"sha256From":"body.json"`, "S3 sha256From"},
		{`"sha256From":"${PRIVATE}.txt"`, "S3 sha256From"},
		{`"sha256From":"length.txt","sha256":"` + digest + `"`, "at most one S3"},
	} {
		writeFile(t, "fixtures/report.json", strings.TrimSuffix(descriptor, "}")+","+tc.field+"}")
		check(1, tc.want)
	}
	writeFile(t, "fixtures/report.json", descriptor)
	strictRun(t, 1, "undefined step", "run", "report.feature")
	for _, tc := range []struct{ from, to, want string }{
		{`"report"`, `"PRIVATE.id"`, "expected an S3 binding"},
		{"report.json", "../PRIVATE.json", id + ":"},
		{"report.json", "${PRIVATE}.json", "literal S3"},
		{step, step + "\n      | PRIVATE |", "does not accept a Data Table"},
		{step, step + "\n      \"\"\"\n      PRIVATE\n      \"\"\"", "does not accept a Data Table"},
	} {
		feature(strings.Replace(step, tc.from, tc.to, 1))
		check(1, tc.want)
	}
	feature(step)
	for _, tc := range []struct{ from, to, want string }{
		{`"lengthFrom":"length.txt"`, `"length":-1`, "S3 byte length"},
		{`"lengthFrom":"length.txt"`, `"length":"66"`, "S3 byte length"},
		{`"id":"${id}"`, `"ID":"","id":"PRIVATE"`, "S3 metadata"},
		{"length.txt", "../PRIVATE.txt", "S3 UTF-8 length fixture"},
		{"body.json", "../PRIVATE.json", "S3 JSON or YAML body"},
	} {
		writeFile(t, "fixtures/report.json", strings.Replace(descriptor, tc.from, tc.to, 1))
		check(1, tc.want)
	}
	writeFile(t, "fixtures/report.json", descriptor)
	for _, invalid := range []string{`{"x":"${PRIVATE[1}"}`, `{"x":1e4097}`} {
		writeFile(t, "fixtures/body.json", invalid)
		check(1, "placeholder or numeric range")
	}
	writeFile(t, "fixtures/body.json", `{"x":"#{regex:[PRIVATE}"}`)
	check(1, "body fixture matcher")
	writeFile(t, "stepport.yaml", strictConfig+"assertions:\n  fixtures:\n    body.json: {literal: true}\n")
	check(0, id+": deferred:")
	// The binary expectation is never decoded, interpolated or parsed as a matcher.
	writeFile(t, "fixtures/report.bin", "\xff\x00${PRIVATE}")
	writeFile(t, "fixtures/report.json", `{"contentType":"application/octet-stream","metadata":{},"length":12,"bytes":"report.bin","sha256From":"report.bin"}`)
	check(0, id+": deferred:")
}

func TestS3WaitDuration(t *testing.T) {
	strictProject(t)
	writeFile(t, "fixtures/report.json", `{"contentType":"application/octet-stream","metadata":{},"length":1,"bytes":"report.bin"}`)
	writeFile(t, "fixtures/report.bin", "x")
	check := func(timeout string, code int, want string) {
		t.Helper()
		writeFile(t, "report.feature", `Feature: PRIVATE
  Scenario: PRIVATE
    Then the S3 object "report" should match "report.json" within "`+timeout+`"
`)
		strictRun(t, code, want, "check", "--catalogue", "s3", "report.feature")
		strictRun(t, code, want, "check", "--strict", "--catalogue", "s3", "report.feature")
	}
	for _, timeout := range []string{"1ns", "1s500ms", "3s"} {
		check(timeout, 0, "s3.waitMatch: deferred:")
	}
	for _, timeout := range []string{"0s", "-1s", "3.000000001s", "1", " 1s", "PRIVATE", "${PRIVATE}", "9223372036854775808ns"} {
		check(timeout, 1, "s3.waitMatch: expected a positive S3 wait duration of at most 3s")
	}
}

func TestS3StrictReferences(t *testing.T) {
	strictProject(t)
	for _, source := range []string{"metadata", "body", "length"} {
		values := map[string]string{source: "${PRIVATE}"}
		writeFile(t, "fixtures/report.json", `{"contentType":"application/json","lengthFrom":"body.txt","sha256From":"body.txt","json":"body.json","metadata":{"id":"`+values["metadata"]+`"}}`)
		writeFile(t, "fixtures/body.txt", values["length"])
		writeFile(t, "fixtures/body.json", `{"id":"`+values["body"]+`"}`)
		for id, suffix := range map[string]string{"s3.match": "", "s3.waitMatch": ` within "3s"`} {
			writeFile(t, "report.feature", `Feature: PRIVATE
  Scenario: PRIVATE
    Then the S3 object "report" should match "report.json"`+suffix+"\n")
			strictRun(t, 0, id+": deferred:", "check", "--catalogue", "s3", "report.feature")
			strictRun(t, 1, "define its scenario value", "check", "--strict", "--catalogue", "s3", "report.feature")
		}
	}
}

func TestS3CaptureChecks(t *testing.T) {
	strictProject(t)
	const (
		match   = `the S3 object "report" should match "report.json"`
		raw     = `the S3 object "report" should match "bytes.json"`
		capture = `I save the S3 object "report" field "$.body.value" as "itemId"`
		request = `I send an HTTP request to "item"`
	)
	writeFile(t, "fixtures/report.json", `{"contentType":"application/json","metadata":{"Report-ID":"PRIVATE"},"length":11,"json":"ok.json"}`)
	writeFile(t, "fixtures/bytes.json", `{"contentType":"text/plain","metadata":{"batch":"PRIVATE"},"length":1,"bytes":"body.bin"}`)
	writeFile(t, "fixtures/body.bin", "x")
	feature := func(steps ...string) {
		t.Helper()
		writeFile(t, "report.feature", "Feature: PRIVATE\n  Scenario: PRIVATE\n    Given "+strings.Join(steps, "\n    And ")+"\n")
	}
	check := func(code int, want string, steps ...string) {
		t.Helper()
		feature(steps...)
		strictRun(t, code, want, "check", "--strict", "--catalogue", "s3", "report.feature")
	}
	for _, tc := range []struct{ from, to, want string }{
		{"report", "PRIVATE.invalid", "S3 binding name"},
		{"$.body.value", "$.body..PRIVATE", "S3 JSON body field"},
		{"$.body.value", "$.metadata.*", "S3 JSON body field"},
		{"$.body.value", "$.metadata.PRIVATE", "S3 JSON body field"},
		{"$.body.value", "$.key", "S3 JSON body field"},
		{"itemId", "PRIVATE[0]", "top-level scenario key"},
		{capture, capture + "\n      | PRIVATE |", "does not accept a Data Table"},
		{capture, capture + "\n      \"\"\"\n      PRIVATE\n      \"\"\"", "does not accept a Data Table"},
	} {
		check(1, tc.want, strings.Replace(capture, tc.from, tc.to, 1))
		strictRun(t, 1, tc.want, "check", "--catalogue", "s3", "report.feature")
	}

	const deferred = "s3.capture: deferred:"
	const needMatch = "match this S3 object"
	for _, steps := range [][]string{
		{capture}, {match, `the S3 object "report" should be present`, capture},
		{match, `the S3 object "report" should be absent`, capture},
		{match, strings.Replace(capture, "report", "other", 1)},
		{match + "\n  Scenario: PRIVATE\n    Given " + capture},
	} {
		check(1, needMatch, steps...)
		strictRun(t, 0, deferred, "check", "--catalogue", "s3", "report.feature")
	}
	metadata := strings.Replace(capture, "$.body.value", "$.metadata['report-id']", 1)
	batch := strings.Replace(capture, "$.body.value", "$.metadata.batch", 1)
	check(1, "select this metadata name", match, batch)
	check(1, "select this metadata name", match, raw, metadata)
	check(1, "compare a JSON body", match, raw, capture)
	check(0, deferred, raw, batch, request)
	check(0, deferred, match, capture, request)
	check(0, deferred, match+` within "1s"`, strings.Replace(raw, "report", "other", 1), capture, metadata, request)
	// Only the live response can establish a unique, non-null body value.
	check(0, deferred, match, strings.Replace(capture, "$.body.value", "$['body'].items[*].id", 1))
}
