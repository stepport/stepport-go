//go:build acceptance

package acceptance_test

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"os"
	"slices"
	"testing"
)

// Read the original provider evidence independently of the metadata checks.
// Never pass server-supplied filenames to the filesystem.
func TestFormCaptures(t *testing.T) {
	suite := externalSuite(t, "stepport.yaml")
	customer, bank := os.Getenv("CUSTOMER_URL"), os.Getenv("BANK_URL")
	for _, tag := range []string{"@P61", "@P62"} {
		t.Run(tag, func(t *testing.T) {
			obs := observation{providers: []string{customer, bank}, before: snapshot(t, customer, bank)}
			if status, report := runScenario(t, suite, tag, &obs); status != 0 {
				t.Fatal(report)
			}
			if len(obs.calls[0]) != 0 || len(obs.calls[1]) != 1 {
				t.Fatal("expected a single direct probe")
			}
			req := obs.calls[1][0].Request
			raw, err := base64.StdEncoding.DecodeString(req.BodyAsBase64)
			if err != nil || len(raw) == 0 || req.Method != "POST" || req.header("Authorization") != "" {
				t.Fatal("invalid form probe")
			}
			kind, params, err := mime.ParseMediaType(req.header("Content-Type"))
			if err != nil {
				t.Fatal("invalid form type")
			}
			if tag == "@P62" {
				fields, err := url.ParseQuery(string(raw))
				if err != nil || kind != "application/x-www-form-urlencoded" || req.URL != "/form/"+obs.customer ||
					len(fields) != 1 || !slices.Equal(fields["tag"], []string{"café + 10%", "a&b=c"}) {
					t.Fatal("encoded form changed the submitted values")
				}
				return
			}
			if kind != "multipart/form-data" || req.URL != "/attachments/"+obs.customer {
				t.Fatal("unexpected attachment probe")
			}
			mr := multipart.NewReader(bytes.NewReader(raw), params["boundary"])
			for i, want := range [][]byte{[]byte("first"), []byte("café"), {0, 255, 128, 10, 13, 10, 36, 123, 120, 125}, {}} {
				part, err := mr.NextPart()
				if err != nil {
					t.Fatalf("missing part %d", i+1)
				}
				got, err := io.ReadAll(part)
				if err != nil || !bytes.Equal(got, want) {
					t.Fatalf("wrong bytes in part %d", i+1)
				}
			}
			if _, err := mr.NextPart(); err != io.EOF {
				t.Fatal("unexpected trailing part")
			}
		})
	}
}
