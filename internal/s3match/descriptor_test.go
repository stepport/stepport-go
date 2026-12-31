package s3match

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, root, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDescriptor(t *testing.T) {
	root := t.TempDir()
	put(t, root, "binary.raw", "\xff\x00")
	put(t, root, "value.yaml", `contentType: application/octet-stream
metadata: {X-ID: "$$${id}", empty: ""}
length: 2
bytes: binary.raw`)
	d, err := Load(root, "value.yaml")
	if err != nil || d.Length != 2 || string(d.Bytes) != "\xff\x00" || d.Metadata["x-id"] != "$$${id}" {
		t.Fatal("invalid binary descriptor", err)
	}
	put(t, root, "binary.raw", "changed")
	got, err := d.Resolve(func(key string) (any, bool) { return "${other}", key == "id" }, 2)
	if err != nil || got.Metadata["x-id"] != "$${other}" || string(got.Bytes) != "\xff\x00" || got.Metadata["empty"] != "" {
		t.Fatal("lost binary or metadata value", err)
	}
}

func TestDescriptorRejectsInvalidInputs(t *testing.T) {
	root := t.TempDir()
	put(t, root, "byte", "x")
	put(t, root, "too-big.txt", strings.Repeat("x", maxBody+1))
	put(t, root, "invalid.txt", "\xff")
	put(t, root, "dynamic.text", "${env.private}")
	put(t, root, "different.txt", "xx")
	const valid = `{"contentType":"text/plain","metadata":{},"length":1,"bytes":"byte"}`
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	put(t, root, "escape/private", "x")
	for _, change := range [][2]string{
		{valid, "not a descriptor"}, {valid, "null"}, {"text/plain", "private"}, {"text/plain", "${private}"},
		{"{}", `{"ID":"x","id":"y"}`}, {"{}", `{"X-AmZ-Meta-Private":"x"}`},
		{"{}", `{"bad field":"x"}`}, {"{}", `{"":"x"}`}, {"{}", `{"x":1}`}, {"{}", "null"},
		{"{}", `{"x":"${bad.id}"}`}, {"{}", `{"x":"\n"}`}, {"{}", `{"x":"` + strings.Repeat("x", maxMetadata) + `"}`},
		{`"length":1`, `"length":1,"length":1`}, {`"length":1`, `"length":1,"extra":true`},
		{`"length":1`, `"length":1,"lengthFrom":"different.txt"`},
		{`"length":1`, `"lengthFrom":"byte"`}, {`"length":1`, `"lengthFrom":"invalid.txt"`},
		{`"length":1`, `"lengthFrom":"different.txt"`}, {`"length":1`, `"lengthFrom":"dynamic.text"`},
		{`"length":1`, `"lengthFrom":"too-big.txt"`}, {`"length":1`, `"lengthFrom":"${id}.txt"`},
		{`"bytes":"byte"`, `"json":"../private.txt"`}, {`"bytes":"byte"`, `"json":"${id}.json"`},
		{`"bytes":"byte"`, `"json":"private.json","bytes":"byte"`},
		{"byte\"", "too-big.txt\""}, {"byte\"", "escape/private\""}, {"byte\"", "../private\""},
		{"byte\"", "${id}\""}, {"byte\"", "absent\""}, {"byte\"", "\""},
		{":1", ":1e0"}, {":1", ":-1"}, {":1", ":-0"}, {":1", ":1.0"}, {":1", `:"1"`}, {":1", ":65537"}, {":1", ":0"},
	} {
		data := strings.Replace(valid, change[0], change[1], 1)
		put(t, root, "private.json", data)
		if _, err := Load(root, "private.json"); err == nil || strings.Contains(err.Error(), "private") {
			t.Errorf("invalid descriptor passed or leaked data for %q", change)
		}
	}
	for _, name := range []string{"private.txt", "${id}.json", "../private.json", "missing.yml"} {
		if _, err := Load(root, name); err == nil || strings.Contains(err.Error(), "private") {
			t.Error("unsafe descriptor reference")
		}
	}
}

func TestTemplateLimits(t *testing.T) {
	root := t.TempDir()
	put(t, root, "length.txt", "${id}\r\n")
	put(t, root, "d.json", `{"contentType":"application/json","metadata":{"id":"${id}"},"lengthFrom":"length.txt","json":"value.yaml"}`)
	d, err := Load(root, "d.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		value any
		limit int
		valid bool
	}{
		{"é", 4, true}, {"é", 3, false}, {"\xff", 16, false}, {nil, 8, false}, {12, 8, false},
		{strings.Repeat("x", maxMetadata-2), maxBody, true}, {strings.Repeat("x", maxMetadata-1), maxBody, false},
		{"\r\n", 99, false},
	} {
		got, err := d.Resolve(func(string) (any, bool) { return tc.value, true }, tc.limit)
		if (err == nil) != tc.valid || tc.valid && got.Length != len(tc.value.(string))+2 {
			t.Error("unexpected result", err)
		}
	}
}
