package s3

import (
	"context"
	"errors"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/redact"
	"github.com/stepport/stepport-go/internal/s3reader"
)

func capture(ctx context.Context, args stepport.Arguments) error {
	if len(args.Values) != 3 || args.Table != nil || args.DocString != nil {
		return errors.New("expected only an S3 binding, field and variable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	value, err := s3reader.VerifiedField(ctx, args.Values[0], args.Values[1])
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	sc, ok := stepport.FromContext(ctx)
	if !ok || sc.Set(args.Values[2], value) != nil {
		return errors.New("cannot save S3 field")
	}
	redact.Remember(ctx, value)
	return nil
}
