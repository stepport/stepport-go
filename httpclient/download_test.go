package httpclient

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

func TestDownloadCases(t *testing.T) {
	data, err := os.ReadFile("../spec/http-downloads.json")
	if err != nil {
		t.Fatal(err)
	}
	type stats struct {
		Size   int64
		SHA256 string
	}
	var spec struct {
		Cases []struct {
			Name, Coding, Error string
			ReadBase64          []byte
			EncodedLimit        *int64
			DecodedLimit        int64
			Uncompressed        bool
			Encoded, Decoded    *stats
		}
	}
	if err := json.Unmarshal(data, &spec); err != nil || len(spec.Cases) == 0 {
		t.Fatal("invalid HTTP download contract")
	}
	for _, tc := range spec.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			for _, src := range []io.Reader{bytes.NewReader(tc.ReadBase64), iotest.OneByteReader(bytes.NewReader(tc.ReadBase64))} {
				res := &http.Response{StatusCode: 200, Body: io.NopCloser(src), Header: http.Header{}, Uncompressed: tc.Uncompressed}
				if tc.Coding != "" {
					res.Header.Set("Content-Encoding", tc.Coding)
				}
				d, err := readDownload(res, tc.EncodedLimit, tc.DecodedLimit)
				if tc.Error != "" {
					part := map[string]string{"encoded": "encoded bytes", "decoded": "decoded bytes", "unavailable": "limit unavailable", "gzip": "failed", "coding": "content encoding"}[tc.Error]
					if part == "" || d != nil || err == nil || !strings.Contains(err.Error(), part) {
						t.Fatalf("expected %s failure, got %v", tc.Error, err)
					}
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				if tc.Decoded == nil || d.decoded.size != tc.Decoded.Size || d.decoded.digest != tc.Decoded.SHA256 {
					t.Error("decoded digest or size mismatch")
				}
				if tc.Encoded == nil {
					if d.encoded != nil {
						t.Error("invented encoded evidence")
					}
				} else if d.encoded == nil || d.encoded.size != tc.Encoded.Size || d.encoded.digest != tc.Encoded.SHA256 {
					t.Error("encoded digest or size mismatch")
				}
			}
		})
	}
}

func TestDownloadCallerCancellation(t *testing.T) {
	s := &state{download: &download{status: 200}}
	ctx, cancel := context.WithCancel(context.WithValue(t.Context(), stateKey{}, s))
	defer cancel()
	closed := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeResponse(t, w, "prefix")
		w.(http.Flusher).Flush()
		cancel()
		<-r.Context().Done()
		close(closed)
	}))
	defer server.Close()
	c := client{cfg: config{BaseURL: server.URL, Timeout: 5 * time.Second}}
	err := c.download(ctx, stepport.Arguments{Values: []string{"GET /long", "1024"}})
	if !errors.Is(err, context.Canceled) || s.download != nil {
		t.Fatalf("expected cancellation without stale evidence, got %v", err)
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not observe cancellation")
	}
}

func TestDownloadSteps(t *testing.T) {
	const secret = "private-receipt-data"
	const body = "\x00\x80\xff" + secret
	stopped := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Receipt", secret)
		switch r.URL.Path {
		case "/binary":
			w.Header().Set("Content-Disposition", `attachment; filename="receipt.bin"`)
			writeResponse(t, w, body)
		case "/short":
			w.Header().Set("Content-Length", "1000")
			writeResponse(t, w, body)
		case "/limit":
			writeResponse(t, w, body)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			close(stopped)
		case "/gzip":
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			if _, err := z.Write([]byte{0, 255, 128, 65}); err != nil {
				t.Error(err)
			}
			if err := z.Close(); err != nil {
				t.Error(err)
			}
		default:
			t.Error("unexpected HTTP download request")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "stepport.yaml")
	if err := os.WriteFile(path, []byte("httpclient:\n  baseURL: "+server.URL+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	suite := stepport.New(stepport.WithConfig(path))
	suite.Use(New())
	const send = `When I download "GET /binary" within 500 decoded bytes
`
	const auto = `When I download "GET /gzip" within 4 decoded bytes
`
	for _, tc := range []struct{ name, steps, want string }{
		{"binary", send + fmt.Sprintf(`Then the HTTP download status should be 200
And the HTTP download header "Content-Disposition" should equal "attachment; filename=\"receipt.bin\""
And the HTTP download "encoded" size should be %d bytes
And the HTTP download "decoded" SHA-256 should equal "%X"`, len(body), sha256.Sum256([]byte(body))), ""},
		{"last download", `Then the HTTP download status should be 200`, "no completed HTTP download"},
		{"missing capture source", `Then I save the HTTP download header "X-Receipt" as "saved"`, "no completed HTTP download"},
		{"unresolved digest", send + `Then the HTTP download "decoded" SHA-256 should equal "${missing}"`, "missing field"},
		{"capture is text", send + `And I save the HTTP download header "X-Receipt" as "saved"
Then the HTTP download "decoded" SHA-256 should equal "${saved}"`, "64-digit"},
		{"missing response", send + `Then the HTTP response body should be empty`, "no HTTP response"},
		{"status", send + `Then the HTTP download status should be 206`, "got 200"},
		{"invalid status", send + `Then the HTTP download status should be 999`, "between 100 and 599"},
		{"header", send + `Then the HTTP download header "X-Receipt" should equal "other"`, "value mismatch"},
		{"invalid header", send + `Then the HTTP download header "X Secret" should equal "other"`, "invalid HTTP download header"},
		{"size", send + `Then the HTTP download "decoded" size should be 1 bytes`, "expected HTTP download"},
		{"digest mismatch", send + `Then the HTTP download "encoded" SHA-256 should equal "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"`, "encoded SHA-256 mismatch"},
		{"invalid digest", send + `Then the HTTP download "decoded" SHA-256 should equal "file.bin"`, "64-digit"},
		{"non-hex digest", send + `Then the HTTP download "decoded" SHA-256 should equal "` + strings.Repeat("Z", 64) + `"`, "64-digit"},
		{"unknown stage", send + `Then the HTTP download "wire" size should be 1 bytes`, "expected encoded or decoded"},
		{"visible", send + `Then the HTTP download encoded measurements should be unavailable`, "are available"},
		{"transparent", auto + `Then the HTTP download encoded measurements should be unavailable`, ""},
		{"hidden", auto + `Then the HTTP download "encoded" size should be 0 bytes`, "unavailable"},
		{"short", `When I download "GET /short" within 1024 decoded bytes`, "read decoded body"},
		{"overflow", `When I download "GET /limit" within 1024 encoded and 2 decoded bytes`, "exceeds 2 decoded bytes"},
		{"bad method", `When I download "POST /invalid" within 1 decoded bytes`, "GET target"},
		{"too large", `When I download "GET /invalid" within 67108865 decoded bytes`, "between 0 and"},
		{"invalid encoded limit", `When I download "GET /invalid" within 9223372036854775808 encoded and 1 decoded bytes`, "between 0 and"},
		{"pending name", `Given I name the next HTTP request "not-buffered"
` + send, "names apply only"},
		{"argument", send + `  | unexpected |`, "unexpected argument"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			feature := []byte("Feature: Binary\nScenario: Transfer\n" + tc.steps)
			runner := godog.TestSuite{ScenarioInitializer: suite.Register, Options: &godog.Options{
				FeatureContents: []godog.Feature{{Name: "binary.feature", Contents: feature}},
				Strict:          true, Concurrency: 1, Format: "progress", NoColors: true, Output: &output, DefaultContext: t.Context(),
			}}
			code := runner.Run()
			if strings.Contains(output.String(), secret) || strings.Contains(output.String(), server.URL) {
				t.Fatal("download revealed private data")
			}
			if (code == 0) != (tc.want == "") || !strings.Contains(output.String(), tc.want) {
				t.Fatalf("expected %q, got %d: %s", tc.want, code, &output)
			}
		})
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("overrun did not close the connection")
	}
}
