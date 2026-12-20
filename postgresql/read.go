package postgresql

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgtype"
)

const readBudget = time.Second

type connection interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	Close(context.Context) error
}

type connect func(context.Context) (connection, error)

func (q Query) read(ctx context.Context, open connect, args []any, want map[string]any) error {
	return q.readQuery(ctx, open, args, false, func(ctx context.Context, rows pgx.Rows) error { return q.compare(ctx, rows, want) })
}

func (q Query) readQuery(ctx context.Context, open connect, args []any, waiting bool, compare func(context.Context, pgx.Rows) error) (err error) {
	ctx, cancel := context.WithTimeout(ctx, readBudget)
	defer cancel()
	if ctx.Err() != nil {
		return readFailure(ctx, ctx.Err())
	}
	conn, err := open(ctx)
	if err != nil {
		return readFailure(ctx, err)
	}
	defer func() {
		// Preserve independent cleanup for immediate assertions. A bounded
		// wait includes Close in the same cancellable attempt as the SELECT.
		cleanup := ctx
		if !waiting {
			var stop context.CancelFunc
			cleanup, stop = context.WithTimeout(context.WithoutCancel(ctx), readBudget)
			defer stop()
		}
		if conn.Close(cleanup) != nil || cleanup.Err() != nil {
			err = errors.Join(err, errors.New("connection cleanup failed"))
		}
	}()
	if ctx.Err() != nil {
		return readFailure(ctx, ctx.Err())
	}
	rows, err := conn.Query(ctx, q.SQL, args...)
	if err != nil {
		if rows != nil {
			rows.Close()
		}
		return readFailure(ctx, err)
	}
	return compare(ctx, rows)
}

func (q Query) compare(ctx context.Context, rows pgx.Rows, want map[string]any) error {
	defer rows.Close()
	count := 0
	match := false
	for rows.Next() {
		count++
		if count == 2 {
			// Close drains the result. An incomplete stream cannot establish
			// the outcome, even after the first row matched.
			rows.Close()
			break
		}
		fields := rows.FieldDescriptions()
		values, err := rows.Values()
		if err != nil {
			return readFailure(ctx, err)
		}
		match = q.matches(fields, values, want)
	}
	if err := rows.Err(); err != nil || ctx.Err() != nil {
		return readFailure(ctx, err)
	}
	switch {
	case count == 0:
		return errors.New("missing")
	case count > 1:
		return errors.New("duplicate")
	case !match:
		return errors.New("mismatch")
	}
	return nil
}

func (q Query) matches(fields []pgconn.FieldDescription, values []any, want map[string]any) bool {
	if len(fields) != len(want) || len(fields) != len(values) {
		return false
	}
	seen := make(map[string]bool, len(fields))
	for i, field := range fields {
		kind, ok := q.Columns[field.Name]
		if !ok || seen[field.Name] || field.DataTypeOID != kind.oid() || values[i] != want[field.Name] {
			return false
		}
		seen[field.Name] = true
	}
	return true
}

func (kind Type) oid() uint32 {
	switch kind {
	case UUID:
		return pgtype.UUIDOID
	case BigInt:
		return pgtype.Int8OID
	case Text:
		return pgtype.TextOID
	}
	return 0
}

// Driver errors may contain credentials, SQL and row data. Never wrap them.
func readFailure(ctx context.Context, err error) error {
	var server *pgconn.PgError
	var oversized *pgproto3.ExceededMaxBodyLenErr
	switch {
	case ctx.Err() == context.Canceled || errors.Is(err, context.Canceled):
		return errors.New("cancelled")
	case ctx.Err() == context.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded) ||
		pgconn.Timeout(err) || errors.As(err, &server) && server.Code == "57014":
		return errors.New("timeout")
	case errors.As(err, &oversized):
		return errors.New("byte limit")
	default:
		return errors.New("unavailable")
	}
}
