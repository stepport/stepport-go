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

func TestFormat(t *testing.T) {
	for want, labels := range map[string][]string{
		"json": {"json", " Application/JSON "},
		"yaml": {"yaml", "yml", "application/yaml", "text/yaml"},
		"xml":  {"xml", "application/xml", "text/xml"},
		"text": {"", "txt", "text", "text/plain"},
		"":     {"csv", "application/octet-stream"},
	} {
		for _, label := range labels {
			if got := Format(label); got != want {
				t.Errorf("Format(%q) = %q, want %q", label, got, want)
			}
		}
	}
}
