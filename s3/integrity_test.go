package s3_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func TestPortableIntegrity(t *testing.T) {
	var vectors struct {
		Cases []struct {
			Name, SHA256, Outcome     string
			FixtureBase64, ReadBase64 []byte
			Length                    int
		}
		JSON struct {
			ID, Fixture, Original, Reordered, SHA256, ReorderedSHA256, Outcome string
		}
	}
	data, err := os.ReadFile("../spec/s3-integrity.json")
	if err != nil || json.Unmarshal(data, &vectors) != nil || len(vectors.Cases) < 8 {
		t.Fatal("invalid S3 integrity vectors")
	}
	const key = "runs/private"
	for _, tc := range vectors.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			const descriptor = `{"contentType":"application/octet-stream","metadata":{},"length":%d,"bytes":"body.bin",%s}`
			files := map[string]string{"body.bin": string(tc.FixtureBase64)}
			check := func(field, want string) {
				t.Helper()
				files["report.json"] = fmt.Sprintf(descriptor, tc.Length, field)
				runMatch(t, files, key, 64, matchReport, want, object(string(tc.ReadBase64), "application/octet-stream", nil))
			}
			want := ""
			if tc.Outcome != "match" {
				want = "S3 " + tc.Outcome
			}
			check(`"sha256":"`+tc.SHA256+`"`, want)
			if tc.Outcome == "match" {
				check(`"sha256From":"body.bin"`, "")
			}
		})
	}

	t.Run("same JSON values and length", func(t *testing.T) {
		v := vectors.JSON
		if strings.ReplaceAll(v.Fixture, "${id}", v.ID) != v.Original || len(v.Original) != len(v.Reordered) {
			t.Fatal("inconsistent S3 JSON vector")
		}
		files := map[string]string{"body.json": v.Fixture, "trusted.txt": v.Fixture}
		check := func(field, body, want string) {
			t.Helper()
			files["report.json"] = `{"contentType":"application/json","metadata":{},"lengthFrom":"trusted.txt","json":"body.json"` + field + `}`
			// Even on a reordered body, the provider claims the original digest.
			out := object(body, "application/json", map[string]string{"sha256": v.SHA256})
			out.ETag = aws.String(v.SHA256)
			out.ChecksumSHA256 = aws.String("MpuonEr4+2GjA8irGjl3St+Ec0OXuLQsoAjduugNGoU=")
			runMatch(t, files, key, 64, matchReport, want, out)
		}
		check("", v.Reordered, "")
		// The same provider fields cannot override the local expectation either.
		check(`,"sha256":"`+v.ReorderedSHA256+`"`, v.Original, "S3 "+v.Outcome)
		check(`,"sha256":"`+v.ReorderedSHA256+`"`, v.Reordered, "")
		for _, field := range []string{`,"sha256":"` + v.SHA256 + `"`, `,"sha256From":"trusted.txt"`} {
			check(field, v.Original, "")
			check(field, v.Reordered, "S3 "+v.Outcome)
		}
	})
}
