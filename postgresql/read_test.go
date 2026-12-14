package postgresql

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type testConn struct {
	query func(context.Context, string, ...any) (pgx.Rows, error)
	close func(context.Context) error
}

func (c testConn) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return c.query(ctx, sql, args...)
}

func (c testConn) Close(ctx context.Context) error { return c.close(ctx) }

type testRows struct {
	pgx.Rows
	fields []pgconn.FieldDescription
	data   [][]any
	index  int
	end    func()
	err    error
	closed bool
}

func (r *testRows) Next() bool {
	if r.index < len(r.data) {
		r.index++
		return true
	}
	if r.end != nil {
		r.end()
	}
	return false
}

func (r *testRows) FieldDescriptions() []pgconn.FieldDescription { return r.fields }
func (r *testRows) Values() ([]any, error)                       { return r.data[r.index-1], nil }
func (r *testRows) Close()                                       { r.closed = true }
func (r *testRows) Err() error                                   { return r.err }

// Translate only the wire representation. The production reader must decide
// cardinality, compare types and handle incomplete results for every vector.
func TestPortableReads(t *testing.T) {
	data, err := os.ReadFile("../spec/postgresql.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Read struct {
			Name      string
			Bindings  []any
			Expected  map[string]any
			TimeoutMs int
		}
		Cases []struct {
			Name, Error, Outcome string
			Rows                 []map[string]any
		}
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&spec); err != nil {
		t.Fatal(err)
	}
	q := Query{
		Name: spec.Read.Name, SQL: "SELECT fixed_projection WHERE customer_id = $1",
		Bindings: []Type{UUID}, Columns: map[string]Type{
			"id": UUID, "customerId": UUID, "amount": BigInt, "currency": Text, "status": Text,
		},
	}
	if readBudget.Milliseconds() != int64(spec.Read.TimeoutMs) {
		t.Fatal("unexpected read budget")
	}
	fixture := map[string]any{"bindings": spec.Read.Bindings, "expected": spec.Read.Expected}
	bound := [16]byte(uuid.MustParse(spec.Read.Bindings[0].(string)))
	for _, tc := range spec.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			rows := &testRows{fields: []pgconn.FieldDescription{
				{Name: "id", DataTypeOID: pgtype.UUIDOID}, {Name: "customerId", DataTypeOID: pgtype.UUIDOID},
				{Name: "amount", DataTypeOID: pgtype.Int8OID}, {Name: "currency", DataTypeOID: pgtype.TextOID},
				{Name: "status", DataTypeOID: pgtype.TextOID},
			}}
			for _, row := range tc.Rows {
				amount := row["amount"]
				if n, ok := amount.(json.Number); ok {
					number, err := n.Int64()
					if err != nil {
						t.Fatal(err)
					}
					amount = number
				} else {
					rows.fields[2].DataTypeOID = pgtype.TextOID
				}
				rows.data = append(rows.data, []any{
					[16]byte(uuid.MustParse(row["id"].(string))), [16]byte(uuid.MustParse(row["customerId"].(string))),
					amount, row["currency"], row["status"],
				})
			}
			secret := errors.New("private connection details")
			opened, queried, closed := 0, 0, 0
			open := func(context.Context) (connection, error) {
				opened++
				switch tc.Error {
				case "connection":
					return nil, secret
				case "stream":
					rows.err = secret
				case "deadline":
					rows.err = context.DeadlineExceeded
				case "cancellation":
					rows.err = context.Canceled
				}
				return testConn{
					query: func(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
						queried++
						if sql != q.SQL || !slices.Equal(args, []any{bound}) {
							t.Fatal("the driver must receive fixed SQL and one bound UUID")
						}
						return rows, nil
					},
					close: func(context.Context) error {
						closed++
						if !rows.closed {
							t.Fatal("released connection before closing rows")
						}
						return nil
					},
				}, nil
			}
			got := "match"
			if err := q.check(t.Context(), open, fixture); err != nil {
				got = err.Error()
			}
			if got != tc.Outcome {
				t.Errorf("got %s, want %s", got, tc.Outcome)
			}
			want := 1
			if tc.Error == "connection" {
				want = 0
			}
			if opened != 1 || queried != want || closed != want {
				t.Errorf("opened %d, queried %d, closed %d", opened, queried, closed)
			}
		})
	}
}

func TestOneReadBudget(t *testing.T) {
	for _, stage := range []string{"before", "connect", "query", "stream", "caller deadline", "cancel stream"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				caller, limit, outcome := 2*time.Second, time.Second, "timeout"
				if stage == "caller deadline" {
					caller = 250 * time.Millisecond
					limit = caller
				}
				ctx, cancel := context.WithTimeout(t.Context(), caller)
				defer cancel()
				if stage == "before" || stage == "cancel stream" {
					outcome, limit = "cancelled", 0
				}
				if stage == "before" {
					cancel()
				}
				start := time.Now()
				q := Query{SQL: "SELECT 1::bigint AS n", Columns: map[string]Type{"n": BigInt}}
				closed := false
				open := func(read context.Context) (connection, error) {
					if stage == "before" {
						t.Fatal("connected after cancellation")
					}
					if stage == "connect" {
						<-read.Done()
						return nil, read.Err()
					}
					if stage != "cancel stream" {
						time.Sleep(100 * time.Millisecond)
					}
					return testConn{
						query: func(read context.Context, _ string, _ ...any) (pgx.Rows, error) {
							if stage == "query" {
								<-read.Done()
								return nil, read.Err()
							}
							return &testRows{
								fields: []pgconn.FieldDescription{{Name: "n", DataTypeOID: pgtype.Int8OID}},
								data:   [][]any{{int64(1)}},
								end: func() {
									if stage == "cancel stream" {
										cancel()
									}
									<-read.Done()
								},
							}, nil
						},
						close: func(cleanup context.Context) error {
							closed = true
							if _, ok := cleanup.Deadline(); !ok || cleanup.Err() != nil {
								t.Error("cleanup requires a fresh bounded context")
							}
							return nil
						},
					}, nil
				}
				err := q.read(ctx, open, nil, map[string]any{"n": int64(1)})
				if err == nil || err.Error() != outcome || time.Since(start) != limit || closed != (stage != "connect" && stage != "before") {
					t.Fatalf("got %v after %v, closed=%t", err, time.Since(start), closed)
				}
			})
		})
	}
}

func TestReadAndCleanupErrors(t *testing.T) {
	for _, outcome := range []string{"missing", "unavailable", "timeout", "cancelled"} {
		t.Run(outcome, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			rows := &testRows{}
			open := func(context.Context) (connection, error) {
				if outcome == "cancelled" {
					cancel()
				}
				return testConn{
					query: func(context.Context, string, ...any) (pgx.Rows, error) {
						switch outcome {
						case "timeout":
							return nil, &pgconn.PgError{Code: "57014", Message: "private SQL"}
						case "unavailable":
							return rows, errors.New("private connection string")
						case "cancelled":
							t.Fatal("queried after cancellation during setup")
						}
						return rows, nil
					},
					close: func(context.Context) error {
						if (outcome == "missing" || outcome == "unavailable") && !rows.closed {
							t.Error("result left open after failure")
						}
						return errors.New("private cleanup error")
					},
				}, nil
			}
			err := (Query{}).read(ctx, open, nil, nil)
			if err == nil || err.Error() != outcome+"\nconnection cleanup failed" {
				t.Fatal("expected both failures with no driver details")
			}
		})
	}
}
