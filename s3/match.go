package s3

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/s3match"
	"github.com/stepport/stepport-go/internal/s3reader"
)

// Prepare all expectations before dispatch. A single observation supplies
// every attribute and the exact bytes, even if the object is overwritten.
func match(root string, limit int, wait bool) func(context.Context, stepport.Arguments) error {
	count, message := 2, "expected an S3 binding name and a fixture"
	if wait {
		count, message = 3, "expected an S3 binding name, a fixture and a duration"
	}
	return func(ctx context.Context, args stepport.Arguments) error {
		target, err := begin(ctx, args, count, message)
		if err != nil {
			return err
		}
		if wait {
			duration, err := s3match.ParseTimeout(args.Values[2])
			if err != nil {
				return err
			}
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, duration)
			defer cancel()
		}
		sc, _ := stepport.FromContext(ctx)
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
		return verify(ctx, target, wait, d, predicate)
	}
}

const (
	maxAttempts   = 8
	retryInterval = 100 * time.Millisecond
)

// Only a confirmed absence can justify another read. Each call to Read
// has its own shorter limit and returns after the body has been closed.
func verify(ctx context.Context, target s3reader.Target, wait bool, d s3match.Descriptor, predicate func(any) (bool, error)) error {
	for n := 1; ; n++ {
		if wait {
			if err := stopped(ctx, n-1); err != nil {
				return err
			}
		}
		got, err := target.Read(ctx)
		if err == nil && got.State == s3reader.Present {
			if err = compare(got, d, predicate); err == nil {
				// Retain checks cancellation and the deadline after copying.
				if err = target.Retain(ctx, got, d.JSON != "", d.Metadata); err == nil {
					return nil
				}
			}
		}
		if wait {
			if stop := stopped(ctx, n); stop != nil {
				return stop
			}
			if err != nil {
				return fmt.Errorf("S3 wait attempt %d: %w", n, err)
			}
		}
		if err != nil {
			return err
		}
		if got.State != s3reader.Missing {
			return errors.New("indeterminate S3 read")
		}
		if !wait {
			return errors.New("S3 object absent")
		}
		if n == maxAttempts {
			return fmt.Errorf("S3 object absent after %d attempts", n)
		}
		select {
		case <-ctx.Done():
		case <-time.After(retryInterval):
		}
	}
}

// The deadline is exclusive even if the timer callback has not run yet.
func stopped(ctx context.Context, attempts int) error {
	err := ctx.Err()
	if err == context.Canceled {
		return context.Canceled
	}
	deadline, _ := ctx.Deadline()
	if err != nil || !time.Now().Before(deadline) {
		return fmt.Errorf("S3 wait timed out after %d attempts: %w", attempts, context.DeadlineExceeded)
	}
	return nil
}

func compare(got s3reader.Observation, d s3match.Descriptor, predicate func(any) (bool, error)) error {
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
	return nil
}
