package fixture

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfinesReads(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "fixtures")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{
		"outside.json":         "42",
		"fixtures/ok.json":     "9007199254740993",
		"fixtures/broken.json": `{"token":"private"`,
		"fixtures/large.json":  strings.Repeat(" ", 1<<20) + "0",
	} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(dir, "outside.json")
	if err := os.Symlink(outside, filepath.Join(root, "link.json")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../outside.json", outside, "link.json", "missing.json", "broken.json", "large.json"} {
		if _, _, err := Load(root, name, nil); err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "private") {
			t.Errorf("%s: unexpected diagnostic %v", name, err)
		}
	}
	if _, _, err := Load("", "ok.json", nil); err == nil {
		t.Error("missing fixture root accepted")
	}
	if _, v, err := Load(root, "ok.json", nil); err != nil || v != json.Number("9007199254740993") {
		t.Fatalf("got %v, %v", v, err)
	}
}

func TestDecode(t *testing.T) {
	for _, src := range []string{"", "{}{}", "false!", "[]\u00a0", "{]"} {
		if _, err := Decode([]byte(src)); err == nil {
			t.Errorf("accepted %q", src)
		}
	}
}

func TestMatch(t *testing.T) {
	for _, tc := range []struct{ want, got, mismatch string }{
		{`{"code":"#{uuid}","v":1.0}`, `{"v":1e0,"code":"12caef12-1234-4fa5-be1c-aabbccddeeff"}`, ""},
		{`{"code":"#{uuid}"}`, `{"code":"bad"}`, "$.code: expected a UUID"},
		{`{"n":9007199254740993}`, `{"n":9007199254740992}`, "$.n: expected 9007199254740993, got 9007199254740992"},
		{`[null]`, `[0]`, "$[0]: value mismatch"},
		{`{"v":null}`, `{}`, "$.v: missing field"},
		{`{}`, `{"v":null}`, "$.v: unexpected field"},
		{`{}`, `{"private\n":null}`, "$: unexpected field"},
		{`{"token":2}`, `{"token":1234}`, "$.token: value mismatch"},
		{`[{"a":true}]`, `[{"a":false}]`, "$[0].a: value mismatch"},
		{`[1,2]`, `[2,1]`, "$[0]: expected 1, got 2"},
		{`[2]`, `[]`, "$: expected 1 items, got 0"},
		{`[]`, `null`, "$: expected an array"},
		{`{}`, `[]`, "$: expected an object"},
	} {
		want, err := Decode([]byte(tc.want))
		if err != nil {
			t.Fatal(err)
		}
		got, err := Decode([]byte(tc.got))
		if err != nil {
			t.Fatal(err)
		}
		err = Match(want, got)
		if (err == nil) != (tc.mismatch == "") || (err != nil && err.Error() != tc.mismatch) {
			t.Errorf("match %s against %s: expected %q, got %v", tc.want, tc.got, tc.mismatch, err)
		}
	}
	if err := Match(uint64(18446744073709551615), json.Number("18446744073709551615")); err != nil {
		t.Fatal(err)
	}
}
