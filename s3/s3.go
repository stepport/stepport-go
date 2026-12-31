// Package s3 registers optional, read-only assertions for named S3 objects.
package s3

import (
	"context"
	"errors"

	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/s3reader"
)

// Reader is the only capability required from the suite's client. An AWS SDK
// v2 client needs an explicit base endpoint, region, credentials and *http.Client.
// Custom implementations must honor cancellation and the supplied options,
// avoid retries, redirects and logging, and return complete, owned responses.
type Reader interface {
	GetObject(context.Context, *awss3.GetObjectInput, ...func(*awss3.Options)) (*awss3.GetObjectOutput, error)
}

// Config restricts all observations to a trusted bucket and run prefix.
// Prefix ends in a slash. MaxBytes must be between 1 and 65536 inclusive.
// Set ConfirmMissing only after verifying the bucket and the reader's ability
// to distinguish missing keys from access failures under that exact prefix.
type Config struct {
	Reader         Reader
	Bucket, Prefix string
	MaxBytes       int
	ConfirmMissing bool
}

// Binding names a relative key template, for example "reports/${reportId}.json".
// Variables lists exactly the top-level scenario strings allowed in the template.
// Substitutions consist of ASCII letters, digits, underscores and hyphens.
type Binding struct {
	Name, Template string
	Variables      []string
}

type extension struct {
	reader   stepport.Extension
	maxBytes int
}

// New freezes the bindings and registers read-only checks at exact object keys.
// Registration makes no requests. The suite retains ownership of the reader.
func New(cfg Config, bindings ...Binding) stepport.Extension {
	definitions := make([]s3reader.Binding, len(bindings))
	for i, b := range bindings {
		definitions[i] = s3reader.Binding(b)
	}
	return extension{s3reader.New(s3reader.Config{
		Reader: cfg.Reader, Bucket: cfg.Bucket, Prefix: cfg.Prefix,
		MaxBytes: cfg.MaxBytes, ConfirmMissing: cfg.ConfirmMissing,
	}, definitions...), cfg.MaxBytes}
}

func (e extension) Name() string { return e.reader.Name() }

func (e extension) Register(r *stepport.Registry) error {
	if err := e.reader.Register(r); err != nil {
		return err
	}
	r.Step(stepport.Step{
		ID: "s3.present", Pattern: "the S3 object {string} should be present",
		Usage:   "Confirm a complete read at the exact bound key.",
		Example: `the S3 object "report" should be present`,
	}, check(s3reader.Present))
	r.Step(stepport.Step{
		ID: "s3.absent", Pattern: "the S3 object {string} should be absent",
		Usage:   "Confirm absence at the exact bound key at this instant.",
		Example: `the S3 object "report" should be absent`,
	}, check(s3reader.Missing))
	r.Step(stepport.Step{
		ID: "s3.match", Pattern: "the S3 object {string} should match {string}",
		Usage:   "Compare content, length and selected metadata in one read.",
		Example: `the S3 object "report" should match "report.json"`,
	}, match(r.Fixtures(), e.maxBytes, false))
	r.Step(stepport.Step{
		ID: "s3.waitMatch", Pattern: "the S3 object {string} should match {string} within {string}",
		Usage:   "Wait for publication at the exact key and compare the first complete response.",
		Example: `the S3 object "report" should match "report.json" within "3s"`,
	}, match(r.Fixtures(), e.maxBytes, true))
	r.Step(stepport.Step{
		ID: "s3.capture", Pattern: "I save the S3 object {string} field {string} as {string}",
		Usage:   "Save one field from the verified object without another read.",
		Example: `I save the S3 object "report" field "$.body.id" as "objectReportId"`,
	}, capture)
	return nil
}

func begin(ctx context.Context, args stepport.Arguments, count int, message string) (s3reader.Target, error) {
	if len(args.Values) == 0 {
		return s3reader.Target{}, errors.New(message)
	}
	target, err := s3reader.Begin(ctx, args.Values[0])
	if len(args.Values) != count || args.Table != nil || args.DocString != nil {
		return s3reader.Target{}, errors.New(message)
	}
	return target, err
}

func check(want s3reader.State) func(context.Context, stepport.Arguments) error {
	return func(ctx context.Context, args stepport.Arguments) error {
		target, err := begin(ctx, args, 1, "expected one S3 binding name")
		if err != nil {
			return err
		}
		observation, err := target.Read(ctx)
		if err != nil {
			return err
		}
		switch observation.State {
		case s3reader.Present:
			if want != s3reader.Present {
				return errors.New("S3 object present")
			}
		case s3reader.Missing:
			if want != s3reader.Missing {
				return errors.New("S3 object absent")
			}
		default:
			return errors.New("indeterminate S3 read")
		}
		return nil
	}
}
