package s3_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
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

type reader struct {
	calls int
	err   error
}

func (r *reader) GetObject(_ context.Context, in *awss3.GetObjectInput, _ ...func(*awss3.Options)) (*awss3.GetObjectOutput, error) {
	r.calls++
	if aws.ToString(in.Bucket) != "test-bucket" || aws.ToString(in.Key) != "runs/test/reports/private.json" {
		return nil, errors.New("unexpected target")
	}
	if r.err != nil {
		return nil, r.err
	}
	return &awss3.GetObjectOutput{Body: io.NopCloser(strings.NewReader("private content"))}, nil
}

func config(r *reader) s3.Config {
	return s3.Config{Reader: r, Bucket: "test-bucket", Prefix: "runs/test/", MaxBytes: 32, ConfirmMissing: true}
}

func TestStandalone(t *testing.T) {
	r := &reader{}
	b := s3.Binding{Name: "report", Template: "reports/private.json"}
	suite := stepport.New()
	suite.Use(s3.New(config(r), b, b))
	if err := suite.Validate(); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("expected a safe duplicate binding error")
	}
	path := filepath.Join(t.TempDir(), "report.feature")
	const feature = `Feature: Reports
  Scenario: A complete read
    Then the S3 object "report" should be present
`
	if err := os.WriteFile(path, []byte(feature), 0600); err != nil {
		t.Fatal(err)
	}
	suite = stepport.New(stepport.WithPaths(path))
	suite.Use(s3.New(config(r), b))
	if err := suite.Validate(); err != nil || r.calls != 0 {
		t.Fatalf("registration should be offline: %v", err)
	}
	suite.Run(t)
	if r.calls != 1 {
		t.Fatal("expected one exact read")
	}
}

func TestGodog(t *testing.T) {
	const present = `the S3 object "report" should be present`
	const absent = `the S3 object "report" should be absent`
	missing := &smithyhttp.ResponseError{
		Response: &smithyhttp.Response{Response: &http.Response{StatusCode: http.StatusNotFound}},
		Err:      &smithy.GenericAPIError{Code: "NoSuchKey", Message: "private detail"},
	}
	for _, tc := range []struct {
		name, step string
		err        error
		want       string
		calls      int
	}{
		{"complete", present, nil, "", 1},
		{"missing", absent, missing, "", 1},
		{"unverified", absent, missing, "indeterminate S3 read", 1},
		{"unexpected object", absent, nil, "S3 object present", 1},
		{"unexpected absence", present, missing, "S3 object absent", 1},
		{"failed read", absent, errors.New("private detail"), "indeterminate S3 read", 1},
		{"unknown", `the S3 object "Report" should be absent`, nil, "unregistered S3 binding", 0},
		{"unsafe", absent, nil, "invalid S3 binding value", 0},
		{"table", present + "\n    | extra |", nil, "expected one S3 binding name", 0},
		{"document", absent + "\n    \"\"\"\n    extra\n    \"\"\"", nil, "expected one S3 binding name", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &reader{err: tc.err}
			cfg := config(r)
			cfg.ConfirmMissing = tc.name != "unverified"
			b := s3.Binding{Name: "report", Template: "reports/${id}.json", Variables: []string{"id"}}
			suite := stepport.New()
			suite.Use(s3.New(cfg, b))
			b.Variables[0] = "changed"
			var output bytes.Buffer
			feature := "Feature: Reports\n  Scenario: Check publication\n    Then " + tc.step + "\n"
			runner := godog.TestSuite{
				ScenarioInitializer: func(sc *godog.ScenarioContext) {
					suite.Register(sc)
					sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
						state, _ := stepport.FromContext(ctx)
						id := "private"
						if tc.name == "unsafe" {
							id = "../private"
						}
						return ctx, state.Set("id", id)
					})
				},
				Options: &godog.Options{DefaultContext: t.Context(), Strict: true, Format: "progress", Output: &output,
					FeatureContents: []godog.Feature{{Name: "report.feature", Contents: []byte(feature)}}},
			}
			status := runner.Run()
			if (status == 0) != (tc.want == "") || !strings.Contains(output.String(), tc.want) ||
				strings.Contains(output.String(), "private") || r.calls != tc.calls {
				t.Fatalf("unexpected diagnostic, result or number of reads (status %d, reads %d)", status, r.calls)
			}
		})
	}
}
