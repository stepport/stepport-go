package s3

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/s3match"
	"github.com/stepport/stepport-go/internal/s3reader"
)

// Prepare all expectations before dispatch. A single observation supplies
// every attribute and the exact bytes, even if the object is overwritten.
func match(root string, limit int) func(context.Context, stepport.Arguments) error {
	return func(ctx context.Context, args stepport.Arguments) error {
		if len(args.Values) != 2 || args.DocString != nil || args.Table != nil {
			return errors.New("expected an S3 binding name and a fixture")
		}
		sc, ok := stepport.FromContext(ctx)
		if !ok {
			return errors.New("S3 scenario unavailable")
		}
		d, err := s3match.Load(root, args.Values[1])
		if err != nil {
			return err
		}
		d, err = d.Resolve(sc.Get, limit)
		if err != nil {
			return err
		}
		var predicate func(any) (bool, error)
		if d.JSON != "" {
			predicate, err = sc.PrepareFixture(d.JSON)
			if err != nil {
				return errors.New("invalid S3 JSON expectation")
			}
		}
		got, err := s3reader.Observe(ctx, args.Values[0])
		if err != nil {
			return err
		}
		if got.State != s3reader.Present {
			return errors.New("S3 object absent")
		}
		if len(got.Body) != d.Length {
			return errors.New("S3 length mismatch")
		}
		if got.ContentType != d.ContentType {
			return errors.New("S3 content type mismatch")
		}
		for name, want := range d.Metadata {
			if value, found := got.Metadata[name]; !found || value != want {
				return errors.New("S3 metadata mismatch")
			}
		}
		if predicate == nil {
			if !bytes.Equal(got.Body, d.Bytes) {
				return errors.New("S3 body mismatch")
			}
		} else {
			value, err := fixture.Decode(got.Body)
			if err != nil {
				return errors.New("invalid S3 JSON body")
			}
			ok, err := predicate(value)
			if err != nil {
				return errors.New("S3 JSON comparison failed")
			}
			if !ok {
				return errors.New("S3 body mismatch")
			}
		}
		if d.SHA256 != nil && sha256.Sum256(got.Body) != *d.SHA256 {
			return errors.New("S3 SHA-256 mismatch")
		}
		return ctx.Err()
	}
}
