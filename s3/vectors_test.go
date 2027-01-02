package s3_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
)

// Replay the provider-neutral observations through the public step. Build
// each trusted fixture from the original vector before changing the response.
func TestPortableMatches(t *testing.T) {
	type sample struct {
		Key, ContentType, Body string
		Size                   int64
		Metadata               map[string]string
	}
	var vectors struct {
		Objects map[string]sample
		Reads   []struct {
			Name, Object, Check, Outcome string
			Change                       struct {
				Body, ContentType *string
				Size              *int64
				Metadata          map[string]string
			}
		}
	}
	data, err := os.ReadFile("../spec/s3-review.json")
	if err != nil || json.Unmarshal(data, &vectors) != nil {
		t.Fatal("invalid S3 review vectors")
	}
	totals := map[string]int{}
	for _, tc := range vectors.Reads {
		if tc.Check != "match" {
			continue
		}
		totals[tc.Outcome]++
		t.Run(tc.Name, func(t *testing.T) {
			base := vectors.Objects[tc.Object]
			d := map[string]any{"contentType": base.ContentType, "metadata": base.Metadata, "length": base.Size}
			field, path := "bytes", "original.bin"
			if base.ContentType == "application/json" {
				field, path = "json", "original.json"
			}
			d[field] = path
			descriptor, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			files := map[string]string{"report.json": string(descriptor), path: base.Body}
			got := base
			var want string
			switch {
			case tc.Change.Body != nil:
				got.Body = *tc.Change.Body
				want = "S3 body mismatch"
			case tc.Change.ContentType != nil:
				got.ContentType = *tc.Change.ContentType
				want = "S3 content type mismatch"
			case tc.Change.Metadata != nil:
				got.Metadata = tc.Change.Metadata
				want = "S3 metadata mismatch"
			}
			if tc.Change.Size != nil {
				got.Size = *tc.Change.Size
				want = "S3 length mismatch"
			}
			if tc.Outcome == "incomplete" {
				want = "indeterminate S3 read"
			}
			if (tc.Outcome == "match") != (want == "") {
				t.Fatal("unexpected portable outcome")
			}
			out := object(got.Body, got.ContentType, got.Metadata)
			out.ContentLength = aws.Int64(got.Size)
			runMatch(t, files, base.Key, 64<<10, matchReport, want, out)
		})
	}
	if totals["match"] < 2 || totals["mismatch"] < 7 || totals["incomplete"] < 2 {
		t.Error("incomplete S3 observations")
	}
}
