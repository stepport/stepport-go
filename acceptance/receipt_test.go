//go:build acceptance

package acceptance_test

import (
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

// Check the pinned fixture through a separate HTTP client. Count exact
// payload bytes even when the response does not declare a length.
func TestReceiptProfiles(t *testing.T) {
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	for _, profile := range []struct {
		name, body string
		length     int64
	}{
		{"fixed", "PAID", 4},
		{"empty", "", 0},
		{"utf8", "caf\xc3\xa9", 5},
		{"slow-headers", "PAID", 4},
		{"slow-body", "PAID", 4},
		{"streamed", "PAID", -1},
	} {
		t.Run(profile.name, func(t *testing.T) {
			target := os.Getenv("APP_URL") + "/test/receipt/" + profile.name
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+os.Getenv("PLAYGROUND_TOKEN"))
			req.Header.Set("X-Correlation-ID", "independent-receipt")
			start := time.Now()
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			headers := time.Since(start)
			if resp.StatusCode != http.StatusOK || resp.ContentLength != profile.length {
				t.Fatalf("unexpected status %d or length %d", resp.StatusCode, resp.ContentLength)
			}
			var first [2]byte
			n, err := io.ReadFull(resp.Body, first[:])
			prefix := time.Since(start)
			if err != nil && !(err == io.EOF && profile.body == "") {
				t.Fatal(err)
			}
			rest, err := io.ReadAll(io.LimitReader(resp.Body, 6))
			elapsed := time.Since(start)
			if err != nil || string(first[:n])+string(rest) != profile.body {
				t.Fatalf("unexpected receipt content (%d bytes)", n+len(rest))
			}
			// Each delayed profile blocks at a different point for 400ms.
			switch profile.name {
			case "slow-headers":
				if headers < 300*time.Millisecond {
					t.Errorf("headers arrived after only %s", headers)
				}
			case "slow-body":
				if prefix-headers < 300*time.Millisecond {
					t.Errorf("body followed headers after only %s", prefix-headers)
				}
			case "streamed":
				if elapsed-prefix < 300*time.Millisecond {
					t.Errorf("receipt ended only %s after the first part", elapsed-prefix)
				}
			}
		})
	}
}
