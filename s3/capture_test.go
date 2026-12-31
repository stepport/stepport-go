package s3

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
	"reflect"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

const (
	checkJSON = `the S3 object "report" should match "json.json"`
	checkRaw  = `the S3 object "archive" should match "bytes.json"`
	saveID    = `I save the S3 object "report" field "$.body.id" as "saved"`
	saveBatch = `I save the S3 object "archive" field "$.metadata.batch" as "saved"`
	noResult  = "no verified S3 object"
)

type captureExamples struct {
	Body     json.RawMessage
	Metadata map[string]string
	Selected map[string][]string
	Captures []struct {
		Comparison, Path, Reject string
		Value                    any
	}
	root string
}

func loadCaptureExamples(t *testing.T) *captureExamples {
	t.Helper()
	data, err := os.ReadFile("../spec/s3-captures.json")
	if err != nil {
		t.Fatal(err)
	}
	v := &captureExamples{root: t.TempDir()}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if dec.Decode(v) != nil || len(v.Captures) < 20 {
		t.Fatal("invalid S3 capture examples")
	}
	write := func(name string, content []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(v.root, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("stepport.yaml", []byte("fixtures: "+v.root+"\n"))
	// Both comparisons see identical JSON bytes. Only a structured comparison
	// permits body selection, keeping the original decimal representation.
	write("body.bin", v.Body)
	write("body.json", bytes.Replace(v.Body, []byte("9007199254740993.0"), []byte("9007199254740993"), 1))
	fields := map[string]string{}
	for name, value := range v.Metadata {
		fields[strings.ToLower(name)] = value
	}
	for mode, filename := range map[string]string{"json": "body.json", "bytes": "body.bin"} {
		meta := map[string]string{}
		for _, field := range v.Selected[mode] {
			value, ok := fields[field]
			if !ok {
				t.Fatal("portable example selects missing metadata")
			}
			meta[field] = value
		}
		descriptor, err := json.Marshal(map[string]any{"contentType": "application/json", "metadata": meta, "length": len(v.Body), mode: filename})
		if err != nil {
			t.Fatal(err)
		}
		write(mode+".json", descriptor)
	}
	return v
}

type captureReader struct {
	*captureExamples
	replies []string
	reads   int
}

func (r *captureReader) GetObject(_ context.Context, in *awss3.GetObjectInput, _ ...func(*awss3.Options)) (*awss3.GetObjectOutput, error) {
	r.reads++
	if r.reads > len(r.replies) || aws.ToString(in.Bucket) != "test-bucket" || aws.ToString(in.Key) != "runs/test/original" {
		return nil, errors.New("unexpected S3 request")
	}
	body := r.Body
	switch r.replies[r.reads-1] {
	case "ok":
	case "wrong":
		body = bytes.Replace(body, []byte("private-report"), []byte("private-change"), 1)
	case "missing":
		return nil, &smithyhttp.ResponseError{
			Response: &smithyhttp.Response{Response: &http.Response{StatusCode: http.StatusNotFound}},
			Err:      &smithy.GenericAPIError{Code: "NoSuchKey"},
		}
	default:
		return nil, errors.New("private transport information")
	}
	return &awss3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader(body)), ContentType: aws.String("application/json"), Metadata: r.Metadata}, nil
}

// Deliberately place a previously captured value into a later step error.
type captureProbe struct{}

func (captureProbe) Name() string { return "probe" }
func (captureProbe) Register(r *stepport.Registry) error {
	r.Step(stepport.Step{
		ID: "probe.report", Pattern: "I report {string}", Example: `I report "${saved}"`, Usage: "Exercise scenario redaction",
	}, func(ctx context.Context, args stepport.Arguments) error {
		state, _ := stepport.FromContext(ctx)
		if args.Values[0] == "object" {
			value, _ := state.Get("saved")
			return fmt.Errorf("reused object %v", value)
		}
		value, err := state.Interpolate(args.Values[0])
		if err != nil {
			return err
		}
		if err := state.Set("saved", "replacement"); err != nil {
			return err
		}
		return fmt.Errorf("reused value %s", value)
	})
	return nil
}

func (v *captureExamples) run(t *testing.T, format, steps, failure string, replies ...string) *stepport.Scenario {
	t.Helper()
	reader := &captureReader{captureExamples: v, replies: replies}
	cfg := Config{Reader: reader, Bucket: "test-bucket", Prefix: "runs/test/", MaxBytes: 1024, ConfirmMissing: true}
	suite := stepport.New(stepport.WithConfig(filepath.Join(v.root, "stepport.yaml")))
	// The two names initially point at the same key, but their comparisons
	// select different metadata and different ways of interpreting the body.
	suite.Use(New(cfg, Binding{Name: "report", Template: "${id}", Variables: []string{"id"}}, Binding{Name: "archive", Template: "original"}), captureProbe{})
	var output bytes.Buffer
	var last context.Context
	var state *stepport.Scenario
	var checkedFailure bool
	args := stepport.Arguments{Values: []string{"report", "$.body.id", "saved"}}
	expectCleared := func(ctx context.Context) {
		if err := capture(ctx, args); err == nil || err.Error() != noResult {
			t.Error("verified report survived invalidation")
		}
	}
	feature := godog.Feature{Name: "capture.feature", Contents: []byte("Feature: Capture\n Scenario: Report\n  Then " + steps + "\n")}
	runner := godog.TestSuite{
		Options: &godog.Options{DefaultContext: t.Context(), Strict: true, NoColors: true, Format: format, Output: &output, FeatureContents: []godog.Feature{feature}},
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			suite.Register(sc)
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				last = ctx
				state, _ = stepport.FromContext(ctx)
				if err := state.Set("id", "original"); err != nil {
					return ctx, err
				}
				return ctx, state.Set("saved", "unchanged")
			})
			sc.Step("^I cancel a capture$", func(ctx context.Context) error {
				canceled, cancel := context.WithCancel(ctx)
				cancel()
				if !errors.Is(capture(canceled, args), context.Canceled) {
					return errors.New("accepted a canceled capture")
				}
				return nil
			})
			sc.StepContext().After(func(ctx context.Context, step *godog.Step, _ godog.StepResultStatus, err error) (context.Context, error) {
				// Godog skips subsequent steps after a failure. Inspect the
				// selection before scenario cleanup can erase the evidence.
				if err != nil && strings.HasPrefix(step.Text, "the S3 object") {
					expectCleared(ctx)
					checkedFailure = true
				}
				return ctx, nil
			})
		},
	}
	status := runner.Run()
	if state == nil || (status == 0) != (failure == "") || !strings.Contains(output.String(), failure) || strings.Contains(output.String(), "private") {
		t.Fatalf("unexpected result or unsafe diagnostic, status %d, expected %q", status, failure)
	}
	expectCleared(context.WithoutCancel(last))
	if !checkedFailure && (strings.HasPrefix(failure, "s3.match:") || strings.HasPrefix(failure, "s3.waitMatch:")) {
		t.Error("missed verification before cleanup")
	}
	if reader.reads != len(replies) {
		t.Fatalf("got %d reads, want %d", reader.reads, len(replies))
	}
	return state
}

func saved(t *testing.T, state *stepport.Scenario, name string, want any) {
	t.Helper()
	if got, ok := state.Get(name); !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("variable %s changed value or type unexpectedly", name)
	}
}

func TestPortableCaptures(t *testing.T) {
	v := loadCaptureExamples(t)
	for _, tc := range v.Captures {
		t.Run(tc.Comparison+"/"+tc.Path, func(t *testing.T) {
			t.Parallel()
			check, save, field := checkJSON, saveID, "$.body.id"
			if tc.Comparison == "bytes" {
				check, save, field = checkRaw, saveBatch, "$.metadata.batch"
			} else if tc.Comparison != "json" {
				t.Fatal("unknown comparison")
			}
			steps := check + "\n  And " + strings.Replace(save, field, tc.Path, 1)
			want, failure := tc.Value, ""
			switch tc.Reject {
			case "":
			case "selector":
				want, failure = "unchanged", "s3.capture: expected an S3 JSON body field or selected metadata name"
			case "selection":
				want, failure = "unchanged", "s3.capture: expected exactly one non-null verified S3 field"
			default:
				t.Fatal("unknown capture outcome")
			}
			state := v.run(t, "progress", steps, failure, "ok")
			saved(t, state, "saved", want)
		})
	}
}

func TestCaptureLifetime(t *testing.T) {
	v := loadCaptureExamples(t)
	const and = "\n  And "
	const unavailable = "s3.capture: " + noResult
	const invalidArgs = "s3.capture: expected only an S3 binding, field and variable"
	for _, tc := range []struct {
		name, steps, failure string
		replies              []string
	}{
		{"before comparison", saveID, unavailable, nil},
		{"canceled", checkJSON + and + "I cancel a capture", "", []string{"ok"}},
		{"unknown binding", strings.Replace(saveID, `"report"`, `"unknown"`, 1), unavailable, nil},
		{"other binding", checkJSON + and + saveBatch, unavailable, []string{"ok"}},
		{"new scenario", checkJSON + "\n Scenario: Fresh\n  Then " + saveID, unavailable, []string{"ok"}},
		{"changed key", checkJSON + and + strings.Replace(saveID, `"saved"`, `"id"`, 1) + and + saveID, unavailable, []string{"ok"}},
		{"presence", checkJSON + and + `the S3 object "report" should be present` + and + saveID, unavailable, []string{"ok", "ok"}},
		{"absence", checkJSON + and + `the S3 object "report" should be absent` + and + saveID, unavailable, []string{"ok", "missing"}},
		{"table", checkJSON + and + saveID + "\n    | extra |", invalidArgs, []string{"ok"}},
		{"document", checkJSON + and + saveID + "\n    \"\"\"\n    extra\n    \"\"\"", invalidArgs, []string{"ok"}},
		{"invalid variable", checkJSON + and + strings.Replace(saveID, `"saved"`, `"bad.name"`, 1), "s3.capture: cannot save S3 field", []string{"ok"}},
		{"failed match", checkJSON + and + checkJSON, "s3.match: S3 body mismatch", []string{"ok", "wrong"}},
		{"failed wait", checkJSON + and + checkJSON + ` within "1s"`, "s3.waitMatch: S3 wait attempt 1: indeterminate S3 read", []string{"ok", "denied"}},
		{"invalid duration", checkJSON + and + checkJSON + ` within "0s"`, "s3.waitMatch: expected a positive S3 wait duration", []string{"ok"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := v.run(t, "progress", tc.steps, tc.failure, tc.replies...)
			saved(t, state, "saved", "unchanged")
		})
	}
}

func TestInterleavedCaptures(t *testing.T) {
	v := loadCaptureExamples(t)
	steps := checkJSON + ` within "1s"
  And ` + checkRaw + `
  And ` + saveID + `
  And I save the S3 object "archive" field "$.metadata.batch" as "batch"
  And I save the S3 object "report" field "$.body.revision" as "revision"`
	state := v.run(t, "progress", steps, "", "ok", "ok")
	saved(t, state, "saved", "private-report")
	saved(t, state, "batch", "private-batch")
	saved(t, state, "revision", json.Number("9007199254740993.0"))
}

func TestCaptureRedaction(t *testing.T) {
	v := loadCaptureExamples(t)
	for _, format := range []string{"progress", "junit"} {
		steps := checkJSON + "\n  And " + strings.Replace(saveID, ".id", ".nested", 1) + "\n  And I report \"object\""
		v.run(t, format, steps, "reused object map[[REDACTED]:[REDACTED]]", "ok")
		for _, tc := range []struct{ check, save, ref string }{
			{checkJSON, saveID, "saved"},
			{checkRaw, saveBatch, "saved"},
			{checkJSON, strings.Replace(saveID, ".id", ".revision", 1), "saved"},
			{checkJSON, strings.Replace(saveID, ".id", ".flags", 1), "saved[0]"},
			{checkJSON, strings.Replace(saveID, ".id", ".items", 1), "saved[0].sku"},
		} {
			steps := tc.check + "\n  And " + tc.save + "\n  And I report \"${" + tc.ref + "}\""
			v.run(t, format, steps, "reused value [REDACTED]", "ok")
		}
	}
}
