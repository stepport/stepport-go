//go:build acceptance

package acceptance_test

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

func TestDownloads(t *testing.T) {
	suite := externalSuite(t, "stepport.yaml")
	providers := []string{os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL")}
	before := snapshot(t, providers...)
	for _, tag := range []string{"@P55", "@P56", "@P57", "@P58", "@P59"} {
		t.Run(tag, func(t *testing.T) {
			observed := observation{providers: providers, before: before}
			status, report := runScenario(t, suite, tag, &observed)
			if status != 0 {
				t.Fatal(report)
			}
			if len(observed.calls[0])+len(observed.calls[1]) != 0 || observed.customer != "" || observed.payment != "" {
				t.Error("binary receipt contacted a dependency or inherited payment state")
			}
		})
	}
}

// Compare reassembled ranges and independently inflated gzip against an
// expectation generated from the fixture definition, without a server digest.
func TestBinaryReceiptBytes(t *testing.T) {
	const size = 2 << 20
	expected := sha256.New()
	cycle := make([]byte, 256)
	for i := range cycle {
		cycle[i] = byte(i)
	}
	for range size / len(cycle) {
		_, _ = expected.Write(cycle)
	}

	receive := func(start, end int, encoding string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), "GET", os.Getenv("APP_URL")+"/test/binary/receipt", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+os.Getenv("PLAYGROUND_TOKEN"))
		req.Header.Set("X-Correlation-ID", "receipt-check")
		req.Header.Set("Accept-Encoding", encoding)
		status := http.StatusOK
		var contentRange string
		if end-start != size {
			status = http.StatusPartialContent
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end-1))
			contentRange = fmt.Sprintf("bytes %d-%d/%d", start, end-1, size)
		}
		res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		// The receipt header describes the whole decoded file, even for 206.
		digest := res.Header.Values("X-Receipt-SHA256")
		if len(digest) != 1 || digest[0] != fmt.Sprintf("%x", expected.Sum(nil)) {
			t.Fatal("expected the independently generated full receipt digest")
		}
		if res.StatusCode != status || res.Header.Get("Content-Range") != contentRange ||
			res.Header.Get("Content-Type") != "application/octet-stream" ||
			res.Header.Get("Content-Disposition") != `attachment; filename="receipt.bin"` {
			t.Fatal("unexpected receipt status, range, media type or disposition")
		}
		return res
	}

	joined := sha256.New()
	for _, span := range [][2]int{{0, 31}, {31, 1048575}, {1048575, size}} {
		res := receive(span[0], span[1], "identity")
		want := int64(span[1] - span[0])
		n, err := io.Copy(joined, io.LimitReader(res.Body, want+1))
		if err != nil || n != want {
			t.Fatal("incomplete or oversized receipt range")
		}
	}
	if !bytes.Equal(joined.Sum(nil), expected.Sum(nil)) {
		t.Fatal("reassembled receipt digest mismatch")
	}

	res := receive(0, size, "gzip")
	if res.Uncompressed || res.Header.Get("Content-Encoding") != "gzip" {
		t.Fatal("expected the encoded receipt")
	}
	// The compressor can change between Playground toolchains. Measure
	// this server's representation rather than hard-coding a flate layout.
	const capBytes = 64 << 10
	encoded := sha256.New()
	raw := &io.LimitedReader{R: res.Body, N: capBytes + 1}
	reader, err := gzip.NewReader(io.TeeReader(raw, encoded))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	decoded := sha256.New()
	n, err := io.Copy(decoded, io.LimitReader(reader, size+1))
	if err != nil || raw.N == 0 || n != size || !bytes.Equal(decoded.Sum(nil), expected.Sum(nil)) {
		t.Fatal("invalid compressed receipt or decoded digest")
	}
	count := capBytes + 1 - raw.N
	checkDownloadSteps(t, gzipHeaders+fmt.Sprintf(`When I download "GET /test/binary/receipt" within %d encoded and 2097152 decoded bytes
Then the HTTP download "encoded" size should be %d bytes
And the HTTP download "encoded" SHA-256 should equal "%x"`, count, count, encoded.Sum(nil)), "")
	checkDownloadSteps(t, gzipHeaders+fmt.Sprintf(`When I download "GET /test/binary/receipt" within %d encoded and 2097152 decoded bytes`, count-1), fmt.Sprintf("exceeds %d encoded bytes", count-1))
	checkDownloadSteps(t, gzipHeaders+`When I download "GET /test/binary/receipt" within 65536 encoded and 2097152 decoded bytes
And I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"
Then the HTTP download "encoded" SHA-256 should equal "${receiptDigest}"`, "encoded SHA-256 mismatch")
}

const gzipHeaders = `Given I set the HTTP request headers
  | name | value |
  | Accept-Encoding | gzip |
`

// Real corrupt responses and one-byte overruns must fail the action itself.
// No additional successful scenarios are counted for these negative controls.
func TestDownloadFailures(t *testing.T) {
	for _, tc := range []struct{ name, steps, want string }{
		{"truncated", gzipHeaders + `When I download "GET /test/binary/corrupt" within 65536 encoded and 2097152 decoded bytes`, "read decoded body"},
		{"decoded", gzipHeaders + `When I download "GET /test/binary/receipt" within 65536 encoded and 2097151 decoded bytes`, "exceeds 2097151 decoded bytes"},
		{"transparent", `When I download "GET /test/binary/receipt" within 65536 encoded and 2097152 decoded bytes`, "encoded limit unavailable"},
		{"buffered", `When I send an HTTP request to "GET /test/binary/receipt"`, "exceeds 1048576 bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkDownloadSteps(t, tc.steps, tc.want)
		})
	}
}

func checkDownloadSteps(t *testing.T, steps, want string) {
	t.Helper()
	suite := externalSuite(t, "stepport.yaml")
	var report bytes.Buffer
	feature := "Feature: Receipt\nScenario: Inspect a download\n" + steps
	runner := godog.TestSuite{ScenarioInitializer: suite.Register, Options: &godog.Options{
		FeatureContents: []godog.Feature{{Name: "download-control.feature", Contents: []byte(feature)}},
		Strict:          true, Concurrency: 1, Format: "progress", Output: &report, NoColors: true, DefaultContext: t.Context(),
	}}
	code := runner.Run()
	checkReport(t, report.String())
	if (code == 0) != (want == "") || !strings.Contains(report.String(), want) {
		t.Fatalf("expected %q, got %s", want, &report)
	}
}
