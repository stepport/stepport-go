package stepport

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// Review fixed observations with the existing core. No AWS SDK, credentials,
// live steps, service implementation or network access are needed.
func TestS3Review(t *testing.T) {
	var review struct {
		Version                        int
		Status, Bucket, Region, Prefix string
		Objects                        map[string]map[string]any
		Reads                          []s3ReviewRead
		Captures                       []struct {
			Object, Path string
			Value        any
			Reject       bool
		}
		Waits []waitVector
	}
	readVectors(t, "s3-review.json", &review)
	if review.Version != 1 || review.Status != "proposed" || review.Bucket != "example-report-bucket" ||
		review.Region != "us-east-1" || review.Prefix != "runs/demo-01/" {
		t.Fatal("unexpected S3 proposal or scope")
	}

	// The held report counts one authorization and one decline. A later
	// authorization belongs only to the next snapshot. Derive the expected
	// bytes from those inputs, never from a downloaded object or its ETag.
	report := func(id string, count int) map[string]any {
		body := fmt.Sprintf(`{"id":"%s","status":"COMPLETED","count":%d}`, id, count)
		return s3ReviewObject(review.Prefix+"reports/"+id+".json", "application/json",
			map[string]any{"report-version": "1", "report-id": id}, body)
	}
	want := map[string]map[string]any{
		"empty": report("ABCDEFGHIJKLMNOPQRSTUVWXYZ", 0),
		"held":  report("BCDEFGHIJKLMNOPQRSTUVWXYZ2", 2),
		"next":  report("CDEFGHIJKLMNOPQRSTUVWXYZ23", 3),
		"inventory": s3ReviewObject(review.Prefix+"exports/stock-42.csv", "text/csv",
			map[string]any{"batch": "stock-42"}, "sku,quantity\nbook-1,2\n"),
	}
	if len(review.Objects) != len(want) || len(review.Reads) == 0 || len(review.Captures) == 0 || len(review.Waits) == 0 {
		t.Fatal("incomplete S3 review")
	}
	sc := newScenario(time.Now, nil)
	for name, expected := range want {
		if err := sc.Match(expected, review.Objects[name], MatchOptions{Literal: true}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}

	for _, read := range review.Reads {
		t.Run("read/"+read.Name, func(t *testing.T) {
			if got := read.compare(t, review.Objects[read.Object]); got != read.Outcome {
				t.Fatalf("got %s, want %s", got, read.Outcome)
			}
		})
	}
	for _, c := range review.Captures {
		t.Run("capture/"+c.Object+"/"+c.Path, func(t *testing.T) {
			// Only a verified snapshot is eligible. Select without a new read.
			snapshot := maps.Clone(review.Objects[c.Object])
			if snapshot == nil {
				t.Fatal("unknown snapshot")
			}
			if snapshot["contentType"] == "application/json" {
				decoder := json.NewDecoder(strings.NewReader(snapshot["body"].(string)))
				decoder.UseNumber()
				var body any
				if err := decoder.Decode(&body); err != nil {
					t.Fatal(err)
				}
				snapshot["body"] = body
			}
			values, err := JSONPath(snapshot, c.Path)
			if err != nil {
				t.Fatal(err)
			}
			if len(values) != 1 || values[0] == nil {
				if !c.Reject {
					t.Fatal("expected one non-null value")
				}
				return
			}
			if c.Reject {
				t.Fatal("unexpected selection")
			}
			if err := sc.Set("captured", values[0]); err != nil {
				t.Fatal(err)
			}
			if value, ok := sc.Get("captured"); !ok || value != c.Value {
				t.Fatal("capture changed value or type")
			}
		})
	}
	for _, wait := range review.Waits {
		t.Run("wait/"+wait.Name, func(t *testing.T) {
			if wait.DurationMs > 3000 || wait.IntervalMs < 100 || len(wait.Reads) > 8 {
				t.Fatal("wait exceeds the review budget")
			}
			for _, read := range wait.Reads {
				if (read.Result == "pending") != (read.Detail == "NoSuchKey") {
					t.Fatal("only a confirmed missing key permits another read")
				}
			}
			synctest.Test(t, wait.run)
		})
	}
}

func s3ReviewObject(key, contentType string, metadata map[string]any, body string) map[string]any {
	return map[string]any{
		"key": key, "contentType": contentType, "metadata": metadata, "body": body,
		"size": json.Number(strconv.Itoa(len(body))), "sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(body))),
	}
}

type s3ReviewRead struct {
	Name, Object, Check, Response, Outcome string
	Change                                 map[string]any
}

// A change replaces fields of a single recorded response. The fixture size
// stands for Content-Length. Recompute the byte count and digest from the body.
func (r s3ReviewRead) compare(t *testing.T, expected map[string]any) string {
	t.Helper()
	if expected == nil || (r.Check != "present" && r.Check != "absent" && r.Check != "match") {
		t.Fatal("unknown object or check")
	}
	switch r.Response {
	case "NoSuchKey":
		if r.Check == "absent" {
			return "match"
		}
		return "mismatch"
	case "AccessDenied", "NoSuchBucket", "404", "timeout":
		return "unknown"
	case "object":
	default:
		t.Fatal("unknown response")
	}
	actual := maps.Clone(expected)
	maps.Copy(actual, r.Change)
	body, ok := actual["body"].(string)
	if !ok {
		t.Fatal("response body must be a string")
	}
	if actual["size"] != json.Number(strconv.Itoa(len(body))) {
		return "incomplete"
	}
	if r.Check == "absent" || expected["key"] != actual["key"] {
		return "mismatch"
	}
	if r.Check == "match" {
		actual["sha256"] = fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
		if err := newScenario(time.Now, nil).Match(expected, actual, MatchOptions{Literal: true}); err != nil {
			return "mismatch"
		}
	}
	return "match"
}
