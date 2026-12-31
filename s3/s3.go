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

// New freezes the bindings and registers one-shot checks at exact object keys.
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
	}, match(r.Fixtures(), e.maxBytes))
	return nil
}

func check(want s3reader.State) func(context.Context, stepport.Arguments) error {
	return func(ctx context.Context, args stepport.Arguments) error {
		if len(args.Values) != 1 || args.Table != nil || args.DocString != nil {
			return errors.New("expected one S3 binding name")
		}
		observation, err := s3reader.Observe(ctx, args.Values[0])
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
