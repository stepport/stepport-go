package s3reader

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

type bindingClient func(ctx context.Context, bucket, key string) (*s3.GetObjectOutput, error)

func (f bindingClient) GetObject(ctx context.Context, in *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	return f(ctx, aws.ToString(in.Bucket), aws.ToString(in.Key))
}

func profile(client bindingClient) Config {
	return Config{Reader: client, Bucket: "example-report-bucket", Prefix: "runs/test-A/", MaxBytes: maxBody, ConfirmMissing: true}
}

func definition() Binding {
	return Binding{Name: "report", Template: "reports/${reportId}.json", Variables: []string{"reportId"}}
}

func TestRegistration(t *testing.T) {
	cfg := profile(func(context.Context, string, string) (*s3.GetObjectOutput, error) {
		t.Fatal("registration must not contact the reader")
		return nil, nil
	})
	check := func(want bool, extensions ...stepport.Extension) {
		t.Helper()
		suite := stepport.New()
		suite.Use(extensions...)
		err := suite.Validate()
		if (err == nil) != want || err != nil && strings.Contains(err.Error(), "private") {
			t.Fatal("unexpected validation result or leaked configuration")
		}
	}
	report := definition()
	check(true, New(cfg, report, Binding{Name: "Report", Template: "other"}))
	check(false, New(cfg))
	check(false, New(cfg, report, report))
	check(false, New(cfg, report), New(cfg, report))
	for _, bad := range []string{"", "x", "UPPER", "bucket..name", "127.0.0.1", "bucket/key", "https://private.example"} {
		c := cfg
		c.Bucket = bad
		check(false, New(c, report))
	}
	for _, bad := range []string{"", "/", "runs", "runs/../", "runs//", "./", "${private}/", "/private/", "s3://other/", "a\\b/", "invalid\x00/"} {
		c := cfg
		c.Prefix = bad
		check(false, New(c, report))
	}
	for _, limit := range []int{-1, 0, maxBody + 1} {
		c := cfg
		c.MaxBytes = limit
		check(false, New(c, report))
	}
	for _, bad := range []Binding{
		{}, {Name: "private/key", Template: "key"}, {Name: "report", Template: "${private}"},
		{Name: "report", Template: "key", Variables: []string{"unused"}},
		{Name: "report", Template: "${id}", Variables: []string{"other"}},
		{Name: "report", Template: "${id}", Variables: []string{"id", "id"}},
		{Name: "report", Template: "${bad.id}", Variables: []string{"bad.id"}},
	} {
		check(false, New(cfg, bad))
	}
	for _, bad := range []string{"", ".", "../a", "/file", "a//b", "a/..", "a\\b", "nested/", "https://private", "${}", "${private", "${${private}}", "$private", "{{private}}", "\xff", strings.Repeat("á", 512)} {
		check(false, New(cfg, Binding{Name: "report", Template: bad}))
	}
	cfg.Reader = nil
	check(false, New(cfg, report))
	cfg.Reader = bindingClient(nil)
	check(false, New(cfg, report))
}

// Custom test glue lets both runners exercise the same internal reader
// without adding patterns to the shipped catalogue.
type testSteps struct {
	before func(context.Context) error
	check  func(context.Context) error
}

func (testSteps) Name() string { return "probe" }
func (s testSteps) Register(r *stepport.Registry) error {
	if s.before != nil {
		r.Before(func(ctx context.Context) (context.Context, error) { return ctx, s.before(ctx) })
	}
	r.Step(stepport.Step{ID: "probe.check", Pattern: "I verify the observation",
		Usage: "Exercise a reader", Example: "I verify the observation"},
		func(ctx context.Context, _ stepport.Arguments) error { return s.check(ctx) })
	return nil
}

const sample = "Feature: Probe\n Scenario: Observe\n  Then I verify the observation\n"

func runExisting(ctx context.Context, suite *stepport.Suite, format string) (int, string) {
	var output bytes.Buffer
	runner := godog.TestSuite{Name: "consumer", ScenarioInitializer: suite.Register,
		Options: &godog.Options{Strict: true, NoColors: true, Format: format, Output: &output, DefaultContext: ctx,
			FeatureContents: []godog.Feature{{Name: "probe.feature", Contents: []byte(sample)}}}}
	status := runner.Run()
	return status, output.String()
}

func reply(value string) *s3.GetObjectOutput {
	return &s3.GetObjectOutput{Body: io.NopCloser(strings.NewReader(value)), ContentLength: aws.Int64(int64(len(value))),
		ContentType: aws.String("text/plain"), Metadata: map[string]string{"Version": "1"}}
}

func TestExactBindings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "probe.feature")
	if err := os.WriteFile(path, []byte(sample), 0600); err != nil {
		t.Fatal(err)
	}
	suite := stepport.New(stepport.WithPaths(path))
	var keys []string
	cfg := profile(func(ctx context.Context, bucket, key string) (*s3.GetObjectOutput, error) {
		if bucket != "example-report-bucket" {
			return nil, errors.New("wrong bucket")
		}
		keys = append(keys, key)
		return reply("complete"), nil
	})
	nested := Binding{Name: "inventory", Template: "Batches/${batch}/résumé #1+?%2F/${item}-${batch}.csv", Variables: []string{"batch", "item"}}
	reader := New(cfg, definition(), nested)
	nested.Variables[0] = "tampered"
	suite.Use(reader, testSteps{check: func(ctx context.Context) error {
		sc, _ := stepport.FromContext(ctx)
		for _, name := range []string{"report", "Report", "private", "inventory", "https://private", ""} {
			if result, err := observe(ctx, name); err == nil || result.State != Indeterminate || strings.Contains(err.Error(), "private") {
				return errors.New("unknown binding or unresolved variable did not fail safely")
			}
		}
		for _, value := range []any{nil, 17, "", "../private", "private/other", "a%2Fb", "x?private", "${private}", "a\n", "..", "x\\y", strings.Repeat("a", 1024)} {
			if err := sc.Set("reportId", value); err != nil {
				return err
			}
			if result, err := observe(ctx, "report"); err == nil || result.State != Indeterminate || strings.Contains(err.Error(), "private") {
				return errors.New("unsafe substitution")
			}
		}
		for name, value := range map[string]string{"reportId": "A_B-9", "batch": "Q2", "item": "pen"} {
			if err := sc.Set(name, value); err != nil {
				return err
			}
		}
		for _, name := range []string{"report", "inventory"} {
			result, err := observe(ctx, name)
			if err != nil || result.State != Present || string(result.Body) != "complete" || result.ContentType != "text/plain" || result.Metadata["version"] != "1" {
				return errors.New("unexpected observation")
			}
		}
		return nil
	}})
	suite.Run(t)
	if status, _ := runExisting(t.Context(), suite, "progress"); status != 0 {
		t.Fatal("existing suite failed")
	}
	if len(keys) != 4 {
		t.Fatalf("got %d reads, expected two per suite", len(keys))
	}
	for i, key := range keys {
		want := "runs/test-A/reports/A_B-9.json"
		if i%2 == 1 {
			want = "runs/test-A/Batches/Q2/résumé #1+?%2F/pen-Q2.csv"
		}
		if key != want {
			t.Fatal("key bytes changed")
		}
	}
}

func TestScopedAbsence(t *testing.T) {
	for _, verified := range []bool{true, false} {
		calls := 0
		cfg := profile(func(context.Context, string, string) (*s3.GetObjectOutput, error) {
			calls++
			return nil, &smithyhttp.ResponseError{Response: &smithyhttp.Response{Response: &http.Response{StatusCode: 404}}, Err: &smithy.GenericAPIError{Code: "NoSuchKey"}}
		})
		cfg.ConfirmMissing = verified
		suite := stepport.New()
		suite.Use(New(cfg, Binding{Name: "empty", Template: "empty"}), testSteps{check: func(ctx context.Context) error {
			result, err := observe(ctx, "empty")
			if verified && (err != nil || result.State != Missing) || !verified && (err == nil || result.State != Indeterminate) {
				return errors.New("unexpected absence evidence")
			}
			return nil
		}})
		if status, _ := runExisting(t.Context(), suite, "progress"); status != 0 || calls != 1 {
			t.Fatal("expected one authorized decision")
		}
	}
}

func TestReaderFailureAndCleanup(t *testing.T) {
	for _, failSetup := range []bool{false, true} {
		for _, format := range []string{"progress", "junit"} {
			calls := 0
			cfg := profile(func(context.Context, string, string) (*s3.GetObjectOutput, error) {
				calls++
				return nil, errors.New("private-token https://private-host?X-Amz-Signature=private-signature Authorization: private")
			})
			var retained context.Context
			suite := stepport.New()
			suite.Use(New(cfg, definition()), testSteps{
				before: func(ctx context.Context) error {
					retained = ctx
					if failSetup {
						return errors.New("fixture setup failed")
					}
					sc, _ := stepport.FromContext(ctx)
					return sc.Set("reportId", "privateId")
				},
				check: func(ctx context.Context) error {
					result, err := observe(ctx, "report")
					if result.State != Indeterminate || err == nil || strings.Contains(err.Error(), "private") {
						return nil
					}
					return err
				},
			})
			status, output := runExisting(t.Context(), suite, format)
			if retained == nil || status == 0 || strings.Contains(output, "private") || strings.Contains(output, "runs/test-A") ||
				format == "junit" && !strings.Contains(output, "<testcase") {
				t.Fatal("expected sanitized failure report")
			}
			if result, err := observe(retained, "report"); err == nil || result.State != Indeterminate || !strings.Contains(err.Error(), "unavailable") {
				t.Fatal("scope survived scenario cleanup")
			}
			if failSetup && calls != 0 || !failSetup && calls != 1 {
				t.Fatal("unexpected I/O during setup or teardown")
			}
		}
	}
}

func TestConcurrentScopes(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ready := make(chan struct{}, 2)
	release := make(chan struct{})
	var wg sync.WaitGroup
	for _, run := range []string{"first", "second"} {
		wg.Go(func() {
			cfg := profile(func(ctx context.Context, bucket, key string) (*s3.GetObjectOutput, error) {
				ready <- struct{}{}
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-release:
				}
				if key != "runs/"+run+"/reports/"+run+".json" {
					return nil, errors.New("crossed scope")
				}
				return reply(run), nil
			})
			cfg.Prefix = "runs/" + run + "/"
			suite := stepport.New()
			suite.Use(New(cfg, definition()), testSteps{check: func(ctx context.Context) error {
				sc, _ := stepport.FromContext(ctx)
				if err := sc.Set("reportId", run); err != nil {
					return err
				}
				result, err := observe(ctx, "report")
				if err != nil || result.State != Present || string(result.Body) != run {
					return errors.New("crossed scope")
				}
				return nil
			}})
			if status, _ := runExisting(ctx, suite, "progress"); status != 0 {
				t.Error("concurrent observation failed")
			}
		})
	}
	for range 2 {
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal("readers did not run concurrently")
		}
	}
	close(release)
	wg.Wait()
}

// Observe performs a single check without retaining the result.
func observe(ctx context.Context, name string) (Observation, error) {
	target, err := Begin(ctx, name)
	if err != nil {
		return Observation{}, err
	}
	return target.Read(ctx)
}
