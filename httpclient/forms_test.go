package httpclient

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

func TestFormContract(t *testing.T) {
	var cases struct {
		Multipart struct {
			MaxParts, MaxBodyBytes int
			Parts                  []struct{ Name, Type, Text, File, Hex string }
			Invalid                []struct{ Path, Error string }
		}
		URLEncoded []struct {
			Fields [][2]string
			Body   string
		}
	}
	data, err := os.ReadFile("../spec/http-forms.json")
	if err != nil || json.Unmarshal(data, &cases) != nil || len(cases.Multipart.Parts) != 4 || len(cases.URLEncoded) != 2 {
		t.Fatal("invalid form contract")
	}
	root := t.TempDir()
	write := func(name string, content []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("huge.bin", bytes.Repeat([]byte{'x'}, cases.Multipart.MaxBodyBytes))
	write("stepport.yaml", fmt.Appendf(nil, "fixtures: %q\n", root))
	suite := stepport.New(stepport.WithConfig(filepath.Join(root, "stepport.yaml")))
	suite.Use(New())
	var calls atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/url" {
			data, err := io.ReadAll(r.Body)
			if err != nil || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Error("wrong URL encoding")
			}
			_, _ = w.Write(data)
			return
		}
		if r.ContentLength != -1 {
			t.Error("expected a streaming request without Content-Length")
		}
		reader, err := r.MultipartReader()
		if err != nil {
			t.Error("missing generated boundary")
			return
		}
		if r.URL.Path == "/cancel" {
			part, err := reader.NextPart()
			if err != nil {
				t.Error("missing first part")
				return
			}
			if _, err := io.ReadFull(part, make([]byte, 512)); err != nil {
				t.Error("missing prefix")
			}
			cancel()
			return
		}
		for i, c := range cases.Multipart.Parts {
			part, err := reader.NextPart()
			if err != nil {
				t.Error("missing form part")
				return
			}
			got, err := io.ReadAll(part)
			if err != nil || part.FileName() != c.File || part.FormName() != c.Name || part.Header.Get("Content-Type") != c.Type ||
				c.File != "" && hex.EncodeToString(got) != c.Hex || c.File == "" && string(got) != c.Text {
				t.Errorf("wrong part %d", i+1)
			}
		}
		if _, err := reader.NextPart(); err != io.EOF {
			t.Error("expected final boundary")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	run := func(ctx context.Context, steps, want string) {
		t.Helper()
		feature := "Feature: Forms\nScenario: Send\n" + strings.ReplaceAll(steps, "<url>", server.URL)
		var out bytes.Buffer
		runner := godog.TestSuite{ScenarioInitializer: suite.Register, Options: &godog.Options{
			DefaultContext: ctx, Strict: true, Concurrency: 1, Format: "progress", NoColors: true, Output: &out,
			FeatureContents: []godog.Feature{{Name: "forms.feature", Contents: []byte(feature)}},
		}}
		code := runner.Run()
		if strings.Contains(out.String(), "private-fixture-marker") || strings.Contains(out.String(), root) {
			t.Fatal("leaked file information")
		}
		if (code == 0) != (want == "") || !strings.Contains(out.String(), want) {
			t.Fatalf("wanted %q, got %d: %s", want, code, &out)
		}
	}
	const head = "When I send a multipart form to \"POST <url>/parts\"\n| name | type | value | file |\n"
	steps := head
	for _, c := range cases.Multipart.Parts {
		if c.File != "" {
			raw, err := hex.DecodeString(c.Hex)
			if err != nil {
				t.Fatal(err)
			}
			write(c.File, raw)
		}
		steps += fmt.Sprintf("| %s | %s | %s | %s |\n", c.Name, c.Type, c.Text, c.File)
	}
	run(t.Context(), steps+"Then the HTTP response status should be 204", "")
	for _, c := range cases.URLEncoded {
		steps := "When I send a URL-encoded form to \"POST <url>/url\"\n| name | value |\n"
		for _, pair := range c.Fields {
			steps += "| " + pair[0] + " | " + pair[1] + " |\n"
		}
		write("expected.txt", []byte(c.Body))
		run(t.Context(), steps+"Then the HTTP response body should match \"expected.txt\"", "")
	}
	for _, c := range cases.Multipart.Invalid {
		run(t.Context(), head+"| file | application/octet-stream | | "+c.Path+" |", c.Error)
	}
	run(t.Context(), head+"| file | text/plain | x | sample.bin |", "empty value")
	run(t.Context(), head+"| file | application/bad type | | sample.bin |", "invalid field")
	run(t.Context(), head+strings.Repeat("| a | text/plain | x | |\n", cases.Multipart.MaxParts+1), "1 to 32")
	run(t.Context(), "Given I set the HTTP request headers\n| name | value |\n| Content-Type | multipart/form-data |\n"+steps, "encoder sets Content-Type")
	if calls.Load() != 3 {
		t.Fatal("a rejected request reached the receiver")
	}

	write("cancel.bin", bytes.Repeat([]byte("private-fixture-marker"), 40000))
	run(ctx, strings.Replace(head, "/parts", "/cancel", 1)+"| file | application/octet-stream | | cancel.bin |", "context canceled")
	if calls.Load() != 4 {
		t.Fatal("cancelled request was not received exactly once")
	}
}

func TestFilePartBounded(t *testing.T) {
	for _, c := range []struct {
		input, want string
		err         error
	}{
		{"ab", "ab", io.ErrUnexpectedEOF}, {"abcd", "abc", nil},
	} {
		data, err := io.ReadAll(&filePart{R: strings.NewReader(c.input), N: 3})
		if err != c.err || string(data) != c.want {
			t.Error("fixture size change escaped the read bound")
		}
	}
}
