package s3_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/s3"
)

// Responses can include a later, matching version that must never be read.
// StartsMs specifies the exact sequence of permitted requests.
type waitCase struct {
	Name, Within, Error             string
	CallerMs, CancelAtMs, ElapsedMs int
	Unconfirmed, InvalidFixture     bool
	StartsMs                        []int
	Responses                       []struct {
		Result  string
		DelayMs int
	}
}

type waitReader struct {
	t *testing.T
	waitCase
	start  time.Time
	calls  int
	bodies []*stream
}

type blockedBody struct{ ctx context.Context }

func (b blockedBody) Read([]byte) (int, error) {
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}

func (r *waitReader) GetObject(ctx context.Context, in *awss3.GetObjectInput, _ ...func(*awss3.Options)) (*awss3.GetObjectOutput, error) {
	i := r.calls
	r.calls++
	if i >= len(r.Responses) || aws.ToString(in.Bucket) != "test-bucket" || aws.ToString(in.Key) != "runs/private" {
		r.t.Error("unexpected S3 request")
		return nil, errors.New("private request")
	}
	if at := time.Since(r.start); i >= len(r.StartsMs) || at != time.Duration(r.StartsMs[i])*time.Millisecond {
		r.t.Errorf("unexpected attempt %d at %v", i+1, at)
	}
	reply := r.Responses[i]
	time.Sleep(time.Duration(reply.DelayMs) * time.Millisecond)
	switch reply.Result {
	case "NoSuchKey", "NoSuchBucket", "AccessDenied":
		status := http.StatusNotFound
		if reply.Result == "AccessDenied" {
			status = http.StatusForbidden
		}
		return nil, &smithyhttp.ResponseError{
			Response: &smithyhttp.Response{Response: &http.Response{StatusCode: status}},
			Err:      &smithy.GenericAPIError{Code: reply.Result, Message: "private details"},
		}
	case "blockedGet":
		<-ctx.Done()
		return nil, ctx.Err()
	}
	out := object("private1", "text/plain", nil)
	body := out.Body.(*stream)
	r.bodies = append(r.bodies, body)
	switch reply.Result {
	case "match":
	case "bodyMismatch":
		body.Reader = strings.NewReader("private2")
	case "blockedBody":
		body.Reader = blockedBody{ctx}
	case "readFailure":
		body.Reader = failedRead{}
	case "closeFailure":
		body.closeErr = errors.New("private close failure")
	default:
		r.t.Errorf("unknown response %q", reply.Result)
	}
	return out, nil
}

func TestPortableWaits(t *testing.T) {
	var vectors struct{ Waits []waitCase }
	data, err := os.ReadFile("../spec/s3-waits.json")
	if err != nil || json.Unmarshal(data, &vectors) != nil || len(vectors.Waits) < 20 {
		t.Fatal("invalid S3 wait vectors")
	}
	root := t.TempDir()
	for name, body := range map[string]string{
		"stepport.yaml": "fixtures: " + root + "\n",
		"report.json":   `{"contentType":"text/plain","metadata":{},"length":8,"bytes":"body.bin","sha256From":"body.bin"}`,
		"body.bin":      "private1",
		"broken.json":   "{}",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range vectors.Waits {
		t.Run(tc.Name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { tc.run(t, root) })
		})
	}
}

func (tc waitCase) run(t *testing.T, root string) {
	ctx := t.Context()
	if tc.CallerMs > 0 {
		parent, cancel := context.WithTimeout(ctx, time.Duration(tc.CallerMs)*time.Millisecond)
		defer cancel()
		ctx = parent
	}
	if tc.CancelAtMs > 0 {
		parent, cancel := context.WithCancel(ctx)
		defer cancel()
		time.AfterFunc(time.Duration(tc.CancelAtMs)*time.Millisecond, cancel)
		ctx = parent
	}
	r := &waitReader{t: t, waitCase: tc, start: time.Now()}
	suite := stepport.New(stepport.WithConfig(filepath.Join(root, "stepport.yaml")))
	cfg := s3.Config{Reader: r, Bucket: "test-bucket", Prefix: "runs/", MaxBytes: 64, ConfirmMissing: !tc.Unconfirmed}
	suite.Use(s3.New(cfg, s3.Binding{Name: "report", Template: "private"}))
	step := matchReport + ` within "` + tc.Within + `"`
	if tc.InvalidFixture {
		step = strings.Replace(step, "report.json", "broken.json", 1)
	}
	var output bytes.Buffer
	f := godog.Feature{Name: "wait.feature", Contents: []byte("Feature: Wait\n  Scenario: Publication\n    Then " + step + "\n")}
	runner := godog.TestSuite{
		ScenarioInitializer: suite.Register,
		Options:             &godog.Options{DefaultContext: ctx, Strict: true, NoColors: true, Format: "progress", Output: &output, FeatureContents: []godog.Feature{f}},
	}
	status := runner.Run()
	if (status == 0) != (tc.Error == "") || tc.Error != "" && !strings.Contains(output.String(), "s3.waitMatch: "+tc.Error) ||
		strings.Contains(output.String(), "private") || exposedDigest.Match(output.Bytes()) {
		t.Errorf("unexpected result or unsafe diagnostic, status %d, expected %q", status, tc.Error)
	}
	if elapsed := time.Since(r.start); r.calls != len(tc.StartsMs) || elapsed != time.Duration(tc.ElapsedMs)*time.Millisecond {
		t.Errorf("got %d reads in %v, want %d in %dms", r.calls, elapsed, len(tc.StartsMs), tc.ElapsedMs)
	}
	for _, body := range r.bodies {
		if body.closes != 1 {
			t.Error("each response must close exactly once")
		}
	}
}
