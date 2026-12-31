package s3_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/s3"
)

const matchReport = `the S3 object "report" should match "report.json"`

var exposedDigest = regexp.MustCompile(`(?i)[0-9a-f]{64}`)

type stream struct {
	io.Reader
	closeErr error
	closes   int
}

func (b *stream) Close() error {
	b.closes++
	return b.closeErr
}

type objects struct {
	key     string
	outputs []*awss3.GetObjectOutput
	calls   int
}

func (r *objects) GetObject(_ context.Context, in *awss3.GetObjectInput, _ ...func(*awss3.Options)) (*awss3.GetObjectOutput, error) {
	r.calls++
	if r.calls > len(r.outputs) || aws.ToString(in.Bucket) != "test-bucket" || aws.ToString(in.Key) != r.key {
		return nil, errors.New("private unexpected read")
	}
	out := r.outputs[r.calls-1]
	if out == nil {
		return nil, &smithyhttp.ResponseError{
			Response: &smithyhttp.Response{Response: &http.Response{StatusCode: http.StatusNotFound}},
			Err:      &smithy.GenericAPIError{Code: "NoSuchKey", Message: "private read"},
		}
	}
	return out, nil
}

func object(body, kind string, meta map[string]string) *awss3.GetObjectOutput {
	return &awss3.GetObjectOutput{Body: &stream{Reader: strings.NewReader(body)}, ContentType: aws.String(kind), Metadata: meta}
}

func runMatch(t *testing.T, files map[string]string, key string, limit int, step, want string, outputs ...*awss3.GetObjectOutput) {
	t.Helper()
	runMatchContext(t, t.Context(), files, key, limit, step, want, outputs...)
}

func runMatchContext(t *testing.T, ctx context.Context, files map[string]string, key string, limit int, step, want string, outputs ...*awss3.GetObjectOutput) {
	t.Helper()
	root := t.TempDir()
	files["stepport.yaml"] = "fixtures: " + root + "\nassertions:\n  fixtures:\n    body.json: {allowExtraFields: true}\n"
	for name, contents := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	r := &objects{key: key, outputs: outputs}
	suite := stepport.New(stepport.WithConfig(filepath.Join(root, "stepport.yaml")))
	cfg := s3.Config{Reader: r, Bucket: "test-bucket", Prefix: "runs/", MaxBytes: limit, ConfirmMissing: true}
	suite.Use(s3.New(cfg, s3.Binding{Name: "report", Template: strings.TrimPrefix(key, "runs/")}))
	var output bytes.Buffer
	f := godog.Feature{Name: "comparison.feature", Contents: []byte("Feature: Compare\n  Scenario: Object\n    Then " + step + "\n")}
	runner := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			suite.Register(sc)
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				state, _ := stepport.FromContext(ctx)
				for k, v := range map[string]any{"id": "private", "number": json.Number("123"), "literal": "#{ignore}"} {
					if err := state.Set(k, v); err != nil {
						return ctx, err
					}
				}
				return ctx, nil
			})
		},
		Options: &godog.Options{DefaultContext: ctx, Strict: true, NoColors: true, Format: "progress", Output: &output, FeatureContents: []godog.Feature{f}},
	}
	status := runner.Run()
	if (status == 0) != (want == "") || want != "" && !strings.Contains(output.String(), "s3.match: "+want) ||
		strings.Contains(output.String(), "private") || exposedDigest.Match(output.Bytes()) || r.calls != len(outputs) {
		t.Fatalf("unexpected result or unsafe diagnostic, status %d, expected %q, reads %d/%d", status, want, r.calls, len(outputs))
	}
	for _, out := range outputs {
		if out != nil && out.Body.(*stream).closes != 1 {
			t.Error("each response must close exactly once")
		}
	}
}

func TestMatchJSON(t *testing.T) {
	const key = "runs/private"
	const descriptor = `{"contentType":"application/json","metadata":{"Job-ID":"${id}","empty":""},"lengthFrom":"trusted.txt","json":"body.json"}`
	const body = `{"k":123,"x":"#{ignore}","extra":true}`
	files := map[string]string{"report.json": descriptor, "body.json": `{"k":"${number}","x":"${literal}"}`, "trusted.txt": body}
	ok := map[string]string{"JOB-id": "private", "empty": "", "unselected": "anything"}
	check := func(content string, meta map[string]string) *awss3.GetObjectOutput {
		return object(content, "application/json", meta)
	}
	runMatch(t, files, key, 64, matchReport, "", check(body, ok))
	runMatch(t, files, key, 64, matchReport, "S3 metadata mismatch", check(body, map[string]string{"job-id": "private"}))
	runMatch(t, files, key, 64, matchReport, "S3 body mismatch", check(strings.Replace(body, "123", `"1"`, 1), ok))
	runMatch(t, files, key, 64, matchReport, "S3 body mismatch", check(strings.Replace(body, "#{ignore}", "different", 1), ok))
	runMatch(t, files, key, 64, matchReport, "invalid S3 JSON body", check(body[:len(body)-1]+"x", ok))

	// An overwrite between observations cannot supply the old body and
	// the new metadata in a single successful assertion.
	oldVersion := check(body, map[string]string{"job-id": "PRIVATE", "empty": ""})
	newVersion := check(strings.Replace(body, "123", "124", 1), ok)
	runMatch(t, files, key, 64, matchReport, "S3 metadata mismatch", oldVersion)
	runMatch(t, files, key, 64, matchReport, "S3 body mismatch", newVersion)
	runMatch(t, files, key, 64, matchReport+"\n    And "+matchReport, "S3 body mismatch",
		check(body, ok), check(strings.Replace(body, "123", "124", 1), ok))
}

func TestMatchRaw(t *testing.T) {
	const key = "runs/private"
	const raw = "\xff\x00${id}\n"
	const kind = "application/octet-stream"
	files := map[string]string{"report.json": fmt.Sprintf(`{"contentType":"application/octet-stream","metadata":{},"length":%d,"bytes":"body.bin"}`, len(raw)), "body.bin": raw}
	ok := func() *awss3.GetObjectOutput { return object(raw, kind, nil) }
	runMatch(t, files, key, len(raw), matchReport, "", ok())
	files["report.json"] = strings.Replace(files["report.json"], `"bytes":`, `"sha256From":"body.bin","bytes":`, 1)
	runMatch(t, files, key, len(raw), matchReport, "", ok())
	runMatch(t, files, key, 64, matchReport, "S3 body mismatch", object(raw[:len(raw)-1]+"\r", kind, nil))
	runMatch(t, files, key, 64, matchReport, "S3 length mismatch", object(raw+"!", kind, nil))
	runMatch(t, files, key, len(raw), matchReport, "indeterminate S3 read", object(raw+"!", kind, nil))
	runMatch(t, files, key, 64, matchReport, "S3 content type mismatch", object(raw, "Application/Octet-Stream", nil))
	for _, length := range []int64{-1, 1, 1000} {
		out := ok()
		out.ContentLength = &length
		runMatch(t, files, key, 64, matchReport, "indeterminate S3 read", out)
	}
	closeFailure := ok()
	closeFailure.Body.(*stream).closeErr = errors.New("private close failure")
	runMatch(t, files, key, 64, matchReport, "indeterminate S3 read", closeFailure)
	interrupted := ok()
	interrupted.Body.(*stream).Reader = io.MultiReader(strings.NewReader(raw), failedRead{})
	runMatch(t, files, key, 64, matchReport, "indeterminate S3 read", interrupted)
	// Even a complete, matching body cannot prove integrity after cancellation.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	canceled := ok()
	canceled.Body.(*stream).Reader = io.MultiReader(strings.NewReader(raw), cancelAtEOF{cancel})
	runMatchContext(t, ctx, files, key, 64, matchReport, "context canceled", canceled)
	files["report.json"] = `{"contentType":"application/octet-stream","metadata":{},"length":0,"bytes":"body.bin"}`
	files["body.bin"] = ""
	runMatch(t, files, key, 64, matchReport, "", object("", kind, nil))
	runMatch(t, files, key, 64, matchReport, "S3 object absent", nil)
}

type failedRead struct{}

func (failedRead) Read([]byte) (int, error) { return 0, errors.New("private interrupted transfer") }

type cancelAtEOF struct{ cancel context.CancelFunc }

func (r cancelAtEOF) Read([]byte) (int, error) {
	r.cancel()
	return 0, io.EOF
}

func TestMatchRejectBeforeRead(t *testing.T) {
	const descriptor = `{"contentType":"application/json","metadata":{"key":"${id}"},"json":"body.json","length":2}`
	files := map[string]string{"report.json": descriptor, "body.json": "{}"}
	const key = "runs/private"
	runMatch(t, files, key, 1, matchReport, "inconsistent S3 fixture length or byte limit")
	files["report.json"] = strings.Replace(descriptor, `"length":2`, `"length":2,"sha256":"${id}"`, 1)
	runMatch(t, files, key, 8, matchReport, "expected an S3 SHA-256 digest")
	files["report.json"] = descriptor
	runMatch(t, files, key, 8, matchReport+"\n      | bad |", "expected an S3 binding name and a fixture")
	runMatch(t, files, key, 8, matchReport+"\n      \"\"\"\n      bad\n      \"\"\"", "expected an S3 binding name and a fixture")
	for _, bad := range []string{`"${missing}"`, `"#{unknown}"`, `{"a":1,"a":2}`, "invalid"} {
		files["body.json"] = bad
		runMatch(t, files, key, 8, matchReport, "invalid S3 JSON expectation")
	}
	files["report.json"] = strings.Replace(descriptor, "body.json", "../private.json", 1)
	runMatch(t, files, key, 8, matchReport, "invalid S3 JSON expectation")
	files["report.json"] = strings.Replace(descriptor, "${id}", "${number}", 1)
	runMatch(t, files, key, 8, matchReport, "invalid S3 metadata template or value")
	files["report.json"] = "private"
	runMatch(t, files, key, 8, matchReport, "expected S3 contentType")
}
