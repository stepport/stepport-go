package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestStorageCheck(t *testing.T) {
	root := t.TempDir()
	for name, data := range map[string]string{
		"ok.json":     `{"id":"${env.PRIVATE}","code":"#{custom}","details":"${generated()}"}`,
		"ok.txt":      `$escape $$ ${items[2].value}`,
		"bad.json":    `{"PRIVATE":1,"PRIVATE":2}`,
		"huge.json":   `{"x":1e-4097}`,
		"index.json":  `{"value":"${PRIVATE[-1]}"}`,
		"bad.txt":     `bad ${PRIVATE`,
		"large.txt":   strings.Repeat("x", 1<<20+1),
		"dynamic.yml": "bindings: '${args}'\norder: '${order}'\nexpected: '${rows}'\n",
		"row.json":    `{"bindings":["${uuid()}"],"expected":{"key":1}}`,
		"rows.json":   `{"bindings":[],"order":"ordered","expected":[{"id":"${input.id}"}]}`,
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		id   string
		args []string
		want string // Empty means valid offline with an explicit runtime warning.
	}{
		{"redis.record", []string{"replay", "key-name", "payment id"}, ""},
		{"redis.absent", []string{"_result", "key"}, ""},
		{"redis.present", []string{"report", "key"}, ""},
		{"redis.match", []string{"report", "key", "ok.json"}, ""},
		{"redis.waitMatch", []string{"report", "key", "ok.txt", "1ns"}, ""},
		{"redis.waitPresent", []string{"report", "key", "9223372036854775807ns"}, ""},
		{"redis.waitPresent", []string{"report", "key", "${budget}"}, ""},
		{"redis.waitAbsent", []string{"report", "key", "${env.PRIVATE}ms"}, ""},
		{"redis.capture", []string{"report", "key", "$", "value"}, ""},
		{"postgresql.row", []string{"byID", "row.json"}, ""},
		{"postgresql.rows", []string{"all", "dynamic.yml"}, ""},
		{"postgresql.wait", []string{"all", "rows.json", "3s"}, ""},
		{"postgresql.capture", []string{"all", "$[0].id", "saved"}, ""},
		{"postgresql.capture", []string{"all", "$[*].id", "saved"}, ""},
		{"postgresql.capture", []string{"all", "$.*.id", "saved"}, ""},
		{"postgresql.capture", []string{"all", "$[999].details[0]", "saved"}, ""},
		{"postgresql.capture", []string{"all", "$[ -1000 ]['id']", "saved"}, ""},
		{"postgresql.capture", []string{"all", "$[-1001].id", "saved"}, "result array"},
		{"postgresql.capture", []string{"all", "$[1000].id", "saved"}, "result array"},
		{"postgresql.capture", []string{"all", "$[0][0]", "saved"}, "result array"},
		{"redis.absent", []string{"PRIVATE.foo", "key"}, "storage name"},
		{"redis.record", []string{"replay", "key", "PRIVATE[0]"}, "top-level"},
		{"redis.present", []string{"report", "key-PRIVATE"}, "binding"},
		{"postgresql.row", []string{strings.Repeat("x", 64), "row.json"}, "storage name"},
		{"redis.capture", []string{"report", "key", "$..PRIVATE", "value"}, "JSONPath"},
		{"postgresql.capture", []string{"all", "$[0].id", "PRIVATE.id"}, "top-level"},
		{"postgresql.capture", []string{"all", "$.PRIVATE", "saved"}, "result array"},
		{"redis.waitAbsent", []string{"report", "key", "0s"}, "positive"},
		{"redis.waitPresent", []string{"report", "key", "-1s"}, "positive"},
		{"redis.waitMatch", []string{"report", "key", "ok.txt", "9223372036854775808ns"}, "positive"},
		{"postgresql.wait", []string{"all", "rows.json", "$${PRIVATE}"}, "positive"},
		{"postgresql.wait", []string{"all", "rows.json", "${PRIVATE"}, "placeholder"},
		{"redis.match", []string{"report", "key", "PRIVATE.xml"}, "extension"},
		{"redis.match", []string{"report", "key", "bad.txt"}, "valid storage fixture"},
		{"redis.match", []string{"report", "key", "large.txt"}, "1 MiB"},
		{"redis.match", []string{"report", "key", "bad.json"}, "valid storage fixture"},
		{"redis.match", []string{"report", "key", "huge.json"}, "numeric range"},
		{"redis.match", []string{"report", "key", "index.json"}, "placeholder"},
		{"redis.match", []string{"report", "key", "../PRIVATE.json"}, badFixture},
		{"postgresql.row", []string{"all", "ok.txt"}, "JSON or YAML"},
		{"postgresql.wait", []string{"all", "missing-PRIVATE.yaml", "1s"}, badFixture},
		{"postgresql.rows", []string{"all", "C:/PRIVATE.json"}, badFixture},
	} {
		t.Run(tc.id, func(t *testing.T) {
			got := checkStorage(tc.id, tc.args, root, nil)
			if strings.Contains(got.message, "PRIVATE") || strings.Contains(got.message, root) {
				t.Fatal("unsafe storage diagnostic")
			}
			if tc.want == "" {
				if !got.deferred || !strings.Contains(got.message, "registered Go suite") {
					t.Errorf("expected deferred storage check, got %+v", got)
				}
			} else if got.deferred || !strings.Contains(got.message, tc.want) {
				t.Errorf("expected a failure containing %q, got %+v", tc.want, got)
			}
		})
	}
}

func TestStorageCheckPostgreSQL(t *testing.T) {
	root := t.TempDir()
	const before = `{"bindings":[],"order":"ordered","expected":`
	rows := func(data string) string { return before + data + "}" }
	columns := make([]string, 65)
	for i := range columns {
		columns[i] = `"c` + strconv.Itoa(i) + `":0`
	}
	for _, tc := range []struct{ name, id, data, want string }{
		{"unregistered data", "row", `{"bindings":[-9223372036854775808,"PRIVATE"],"expected":{"custom":"x"}}`, ""},
		{"empty", "rows", rows(`[]`), ""},
		{"maximum columns", "rows", rows("[{" + strings.Join(columns[:64], ",") + "}]"), ""},
		{"whole object", "rows", `"${generated()}"`, ""},
		{"unknown column", "rows", rows(`[{"${name}":1},{"n":2}]`), ""},
		{"generated", "rows", rows(`["${list[2]}",{"n":"${value}"},{"n":false}]`), ""},
		{"compatible", "rows", rows(`[{"n":"1.0"},{"n":1.000},{"n":null}]`), ""},
		{"exact", "rows", rows(`[{"n":9007199254740993.25,"j":{"json":[false,null]},"ok":true}]`), ""},
		{"legacy array", "row", `{"bindings":[],"expected":[]}`, "row objects"},
		{"legacy null", "row", `{"bindings":[],"expected":{"v":null}}`, "signed 64-bit"},
		{"legacy boolean", "row", `{"bindings":[],"expected":{"v":true}}`, "signed 64-bit"},
		{"legacy fractional", "row", `{"bindings":[],"expected":{"v":1.2}}`, "signed 64-bit"},
		{"extra", "row", `{"bindings":[],"expected":{"v":2},"PRIVATE":false}`, "bindings"},
		{"invalid key", "row", `{"bindings":[],"PRIVATE":{"v":2}}`, "field"},
		{"bindings", "row", `{"bindings":{},"expected":{"v":2}}`, "bindings"},
		{"env is text", "row", `{"bindings":"${env.PRIVATE}","expected":{"v":2}}`, "bindings"},
		{"builtin is text", "rows", rows(`["${uuid()}"]`), "row objects"},
		{"boolean binding", "rows", `{"bindings":[false],"expected":[],"order":"ordered"}`, "bindings"},
		{"overflow", "row", `{"bindings":[9223372036854775808],"expected":{"v":1}}`, "signed 64-bit"},
		{"order", "rows", `{"bindings":[],"expected":[],"order":"PRIVATE"}`, "order"},
		{"escaped", "rows", `{"bindings":[],"expected":[],"order":"$${order}"}`, "order"},
		{"no order", "rows", `{"bindings":[],"expected":[]}`, "order"},
		{"wrong shape", "rows", rows(`{}`), "array"},
		{"empty row", "rows", rows(`[{}]`), "row objects"},
		{"different columns", "rows", rows(`[{"x":null},{"y":1}]`), "same PostgreSQL columns"},
		{"different width", "rows", rows(`[{"x":1},{"x":1,"y":1}]`), "same PostgreSQL columns"},
		{"type mismatch", "rows", rows(`[{"x":1},{"x":true}]`), "incompatible"},
		{"text and boolean", "rows", rows(`[{"x":"${env.PRIVATE}"},{"x":true}]`), "incompatible"},
		{"not a decimal", "rows", rows(`[{"x":"PRIVATE"},{"x":2.25}]`), "incompatible"},
		{"invalid column", "rows", rows(`[{"PRIVATE.x":1}]`), "column name"},
		{"bare object", "rows", rows(`[{"x":{"PRIVATE":1}}]`), "wrapper"},
		{"bare array", "rows", rows(`[{"x":[1]}]`), "wrapper"},
		{"invalid numeric", "rows", rows(`[{"x":{"json":{"amount":1e4097}}}]`), "numeric range"},
		{"invalid placeholder", "rows", rows(`[{"x":"${env.PRIVATE.thing}"}]`), "placeholder"},
		{"too many columns", "rows", rows("[{" + strings.Join(columns, ",") + "}]"), "64 columns"},
		{"stable first error", "rows", rows(`[{"z":[],"a.x":1}]`), "column name"},
		{"too many rows", "rows", rows("[" + strings.Repeat(`{"x":1},`, 1000) + `{"x":2}]`), "1000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(root, "rows.json"), []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			issue := checkStorage("postgresql."+tc.id, []string{"custom", "rows.json"}, root, nil)
			if issue.deferred != (tc.want == "") || !strings.Contains(issue.message, tc.want) ||
				strings.Contains(issue.message, "PRIVATE") {
				t.Errorf("expected %q, got %+v", tc.want, issue)
			}
		})
	}
}
