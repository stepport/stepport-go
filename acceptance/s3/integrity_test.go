//go:build acceptance

package s3_test

import (
	"fmt"
	"testing"
)

// Change one attribute of a known report at a time. Setup only writes
// conditional copies outside the publisher's namespace. Each case runs
// the same step and trusted descriptor as P102 against its own prefix.
func (f *fixture) integrityControls(t *testing.T, id, stale string) {
	t.Helper()
	if id == stale || len(id) != len(stale) {
		t.Fatal("expected two distinct report IDs of equal length")
	}
	for _, tc := range []struct {
		name, failure string
		change        func(*reportObject)
	}{
		{"valid", "", func(*reportObject) {}},
		{"reordered", "s3.match: S3 SHA-256 mismatch", func(o *reportObject) {
			o.body = fmt.Sprintf(`{"id":"%s","count":2,"status":"COMPLETED"}`, id)
		}},
		{"stale-id", "s3.match: S3 body mismatch", func(o *reportObject) {
			o.body = expectedReport(stale, 2).body
		}},
		{"wrong-count", "s3.match: S3 body mismatch", func(o *reportObject) {
			o.body = expectedReport(id, 3).body
		}},
		{"truncated", "s3.match: S3 length mismatch", func(o *reportObject) {
			o.body = o.body[:len(o.body)-1]
		}},
		{"content-type", "s3.match: S3 content type mismatch", func(o *reportObject) {
			o.contentType = "text/plain"
		}},
		{"missing-metadata", "s3.match: S3 metadata mismatch", func(o *reportObject) {
			delete(o.metadata, "report-version")
		}},
		{"changed-metadata", "s3.match: S3 metadata mismatch", func(o *reportObject) {
			o.metadata["report-id"] = stale
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sample := expectedReport(id, 2)
			tc.change(sample)
			prefix := f.controlCopy(t, tc.name, id, sample)
			c := reportCase{fixture: f, name: tc.name, id: id, bucket: bucket, prefix: prefix}
			c.run(t, matchPopulated, tc.failure)
		})
	}
}

func (f *fixture) controlCopy(t *testing.T, name, id string, sample *reportObject) string {
	t.Helper()
	prefix := f.prefix + "controls/" + name + "/"
	if err := f.check(t.Context(), bucket, prefix, id, "NoSuchKey"); err != nil {
		t.Fatal(err)
	}
	// An interrupted PUT can leave an object even without a reply.
	t.Cleanup(func() { f.remove(t, prefix, id) })
	path := key(prefix, id)
	f.seed(t, path, sample)
	if _, err := independentGet(t.Context(), f.probe, bucket, path, sample, ""); err != nil {
		t.Fatal("fixture did not preserve the control")
	}
	return prefix
}
