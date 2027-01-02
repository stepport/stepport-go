package s3match

import (
	"crypto/sha256"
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

func TestDigestSources(t *testing.T) {
	root := t.TempDir()
	put(t, root, "trusted.txt", "${id}\r\n")
	put(t, root, "expect.yaml", `contentType: application/json
metadata: {}
lengthFrom: trusted.txt
sha256From: trusted.txt
json: body.json`)
	d, err := Load(root, "expect.yaml")
	if err != nil || d.SHA256 != nil {
		t.Fatal("unexpected digest before substitution", err)
	}
	put(t, root, "trusted.txt", "changed")
	for _, value := range []string{"é", "${nested}", strings.Repeat("x", maxBody-2)} {
		get := func(string) (any, bool) { return value, true }
		got, err := d.Resolve(get, maxBody)
		if err != nil || got.Length != len(value)+2 || got.SHA256 == nil || *got.SHA256 != sha256.Sum256([]byte(value+"\r\n")) {
			t.Fatal("expected length and digest from one rendered local template", err)
		}
		if bad, err := d.Resolve(get, got.Length-1); err == nil || bad.SHA256 != nil {
			t.Fatal("over-budget template returned a digest")
		}
	}
}

func TestInvalidDigest(t *testing.T) {
	root := t.TempDir()
	put(t, root, "sample.txt", "x")
	const prefix = `{"contentType":"text/plain","metadata":{},"length":1,"bytes":"sample.txt",`
	const hash = "2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881"
	reject := func(contents string) {
		t.Helper()
		put(t, root, "descriptor.json", contents)
		if _, err := Load(root, "descriptor.json"); err == nil || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), hash) {
			t.Fatal("accepted or exposed an invalid digest")
		}
	}
	for _, s := range []string{"", hash[1:], hash + "0", "g" + hash[1:], strings.ToUpper(hash), "sha256:" + hash, " " + hash, hash + " ", "${private}"} {
		reject(prefix + `"sha256":"` + s + `"}`)
	}
	for _, field := range []string{
		`"sha256":0`, `"sha256":null`, `"sha256":{}`, `"sha256":"` + hash + `","sha256":"` + hash + `"`,
		`"sha256From":false`, `"sha256From":null`, `"sha256From":""`, `"sha256From":"./sample.txt"`,
		`"sha256From":"sample.txt","sha256":"` + hash + `"`, `"sha256From":"sample.txt","private":true`,
	} {
		reject(prefix + field + "}")
	}
	reject(strings.Replace(prefix, `"length":1`, `"lengthFrom":"sample.txt"`, 1) + `"sha256From":"sample.txt"}`)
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
