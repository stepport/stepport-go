package postgresql

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stepport/stepport-go"
)

func historyResult() Result {
	return Result{
		Query: Query{Name: "history", SQL: "SELECT amount, status FROM decisions WHERE customer = $1 ORDER BY amount, id",
			Bindings: []Type{Text}, Columns: map[string]Type{"amount": BigInt, "status": Text}},
		MaxRows: 10, MaxBytes: 1024,
	}
}

func TestResultRegistration(t *testing.T) {
	reader := Reader{URL: readerURL}
	for _, change := range []func(*Result){
		func(d *Result) { d.SQL = "UPDATE private" },
		func(d *Result) { d.Name = "private.name" },
		func(d *Result) { d.Columns["private"] = "unsupported" },
		func(d *Result) { d.Bindings = []Type{Date} },
		func(d *Result) { d.Nullable = []string{"private"} },
		func(d *Result) { d.Nullable = []string{"amount", "amount"} },
		func(d *Result) { d.MaxRows = 1001 },
		func(d *Result) { d.MaxRows = -1 },
		func(d *Result) { d.MaxBytes = 4<<20 + 1 },
		func(d *Result) { d.MaxBytes = -1 },
	} {
		d := historyResult()
		change(&d)
		s := stepport.New()
		s.Use(NewResults(reader, d))
		if err := s.Validate(); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("expected redacted result definition failure")
		}
	}
	d := historyResult()
	combined := Reader{URL: readerURL, Queries: []Query{d.Query}}
	for _, ext := range []stepport.Extension{
		NewResults(reader), NewResults(Reader{}, d), NewResults(reader, d, d), NewResults(combined, d),
		New(readerURL, Query{Name: "legacy", SQL: "SELECT true AS flag", Columns: map[string]Type{"flag": Boolean}}),
	} {
		s := stepport.New()
		s.Use(ext)
		if s.Validate() == nil {
			t.Fatal("accepted invalid extension")
		}
	}
	d.Name = "second"
	d.MaxRows, d.MaxBytes = 0, 0
	d.Nullable = []string{"amount"}
	ext := NewResults(combined, d).(resultsExtension)
	d.Columns["amount"] = "private"
	d.Bindings[0] = Boolean
	d.Nullable[0] = "private"
	combined.Queries[0].Name = "second"
	s := stepport.New()
	s.Use(ext)
	if err := s.Validate(); err != nil || ext.results[0].MaxRows != 100 || ext.results[0].MaxBytes != 1<<20 {
		t.Fatal("registration must copy definitions and apply defaults")
	}
}

func TestResultConfig(t *testing.T) {
	if err := readFailure(t.Context(), &pgproto3.ExceededMaxBodyLenErr{}); err.Error() != "byte limit" {
		t.Fatal("expected redacted frame limit failure")
	}
	cfg, err := resultConfig(readerURL + "&timezone=Pacific%2FApia&datestyle=SQL&CLIENT_ENCODING=LATIN1&DEFAULT_TRANSACTION_READ_ONLY=off&Statement_timeout=0")
	if err != nil {
		t.Fatal("invalid test URL")
	}
	for name, want := range map[string]string{"DateStyle": "ISO, YMD", "TimeZone": "UTC", "client_encoding": "UTF8", "default_transaction_read_only": "on", "statement_timeout": "1s"} {
		if cfg.RuntimeParams[name] != want {
			t.Fatalf("unexpected value for %s", name)
		}
		for k := range cfg.RuntimeParams {
			if k != name && strings.EqualFold(k, name) {
				t.Fatalf("conflicting %s", name)
			}
		}
	}
	if cfg.MaxProtocolMessageBodyLen <= 0 || cfg.MaxProtocolMessageBodyLen > maxResultBytes+258 {
		t.Fatal("expected bounded protocol frames")
	}
}

func TestInvalidResultFixtures(t *testing.T) {
	d := historyResult()
	d.Nullable = []string{"status"}
	d.MaxRows = 4
	valid := []any{"customer"}
	huge := strings.Repeat("x", 1<<20)
	repeated := map[string]any{"amount": 1, "status": huge}
	for _, doc := range []map[string]any{
		{"order": "ordered", "expected": []any{}},
		{"bindings": []any{nil}, "order": "ordered", "expected": []any{}},
		{"bindings": []any{"a\x00b"}, "order": "ordered", "expected": []any{}},
		{"bindings": []any{string([]byte{0xff})}, "order": "ordered", "expected": []any{}},
		{"bindings": valid, "expected": []any{}},
		{"bindings": valid, "order": "any", "expected": []any{}},
		{"bindings": valid, "order": "ordered", "expected": []any{}, "sql": "private"},
		{"bindings": valid, "order": "ordered", "expected": nil},
		{"bindings": valid, "order": "ordered", "expected": map[string]any{}},
		{"bindings": valid, "order": "ordered", "expected": []any{map[string]any{"amount": 1, "private": nil}}},
		{"bindings": valid, "order": "ordered", "expected": []any{map[string]any{"amount": nil, "status": nil}}},
		{"bindings": valid, "order": "unordered", "expected": []any{1, 2, 3, 4, 5}},
		{"bindings": valid, "order": "unordered", "expected": []any{repeated, repeated, repeated, repeated}},
	} {
		_, err := d.projection().check(t.Context(), func(context.Context) (connection, error) {
			t.Fatal("invalid fixture reached PostgreSQL")
			return nil, nil
		}, doc, "")
		if err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("expected safe preflight failure")
		}
	}
}

type wireRows struct {
	*testRows
	cells    [][][]byte
	closeErr error
}

func (r *wireRows) RawValues() [][]byte { return r.cells[r.index-1] }

func (r *wireRows) Close() {
	r.closed = true
	r.err = r.closeErr
}

func wireResult() *wireRows {
	return &wireRows{testRows: &testRows{fields: []pgconn.FieldDescription{
		{Name: "status", DataTypeOID: pgtype.TextOID}, {Name: "amount", DataTypeOID: pgtype.Int8OID},
	}}}
}

func (r *wireRows) add(status, amount string) {
	r.cells = append(r.cells, [][]byte{[]byte(status), []byte(amount)})
	r.data = append(r.data, nil)
}

// Translate the portable rows to a projection in a different column order.
// Errors reported only by Close must still invalidate a complete prefix.
func TestResultVectors(t *testing.T) {
	f, err := os.Open("../spec/postgresql-rows.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var vectors struct {
		Rows  map[string]map[string]any
		Cases []struct {
			Name, Order, Fault, Outcome string
			Read, Expected              []string
		}
	}
	decoder := json.NewDecoder(f)
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if decoder.Decode(&vectors) != nil || len(vectors.Cases) < 24 || decoder.Decode(new(any)) != io.EOF {
		t.Fatal("invalid portable results")
	}
	for _, tc := range vectors.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			d := historyResult()
			rows := wireResult()
			expected := make([]any, len(tc.Expected))
			for i, name := range tc.Expected {
				expected[i] = vectors.Rows[name]
			}
			for _, name := range tc.Read {
				row := vectors.Rows[name]
				rows.add(row["status"].(string), row["amount"].(json.Number).String())
			}
			var queryErr, closeErr error
			private := errors.New("private row, SQL and credentials")
			switch tc.Fault {
			case "":
			case "name":
				rows.fields[0].Name = "private"
			case "type":
				rows.fields[1].DataTypeOID = pgtype.Int4OID
			case "duplicate":
				rows.fields[1] = rows.fields[0]
			case "column":
				rows.fields = rows.fields[:1]
			case "partial":
				rows.cells[0] = rows.cells[0][:1]
			case "stream":
				rows.closeErr = private
			case "denied":
				queryErr = private
			case "cancel":
				rows.end = cancel
			case "close":
				closeErr = private
			case "rows":
				d.MaxRows = 1
			case "exact":
				d.MaxBytes = 14
			case "bytes":
				d.MaxBytes = 25
			default:
				t.Fatal("unknown case")
			}
			opened, queried, closed := 0, 0, 0
			open := func(context.Context) (connection, error) {
				opened++
				return testConn{
					query: func(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
						queried++
						if sql != d.SQL || !reflect.DeepEqual(args, []any{pgx.QueryResultFormats{pgx.TextFormatCode}, "customer"}) {
							t.Fatal("expected one fixed SELECT with a bound argument and text format")
						}
						return rows, queryErr
					},
					close: func(cleanup context.Context) error {
						closed++
						if _, ok := cleanup.Deadline(); !ok || cleanup.Err() != nil || !rows.closed {
							t.Fatal("expected row and connection cleanup")
						}
						return closeErr
					},
				}, nil
			}
			got := "match"
			snapshot, err := d.projection().check(ctx, open, map[string]any{"bindings": []any{"customer"}, "order": tc.Order, "expected": expected}, "")
			if err != nil {
				got = err.Error()
			}
			if err != nil || tc.Order == "unordered" && len(expected) > 1 {
				if snapshot != nil {
					t.Fatal("failed or ambiguous result returned a snapshot")
				}
			} else if !reflect.DeepEqual(snapshot, expected) {
				t.Fatal("snapshot lost a row, type or column")
			}
			if got != tc.Outcome || opened != 1 || queried != 1 || closed != 1 {
				t.Fatalf("got %s, expected %s with one complete read", got, tc.Outcome)
			}
		})
	}
}

func TestResultBudget(t *testing.T) {
	for _, stage := range []string{"stream", "cleanup"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				open := func(ctx context.Context) (connection, error) {
					time.Sleep(100 * time.Millisecond)
					return testConn{
						query: func(context.Context, string, ...any) (pgx.Rows, error) {
							rows := wireResult()
							if stage == "stream" {
								rows.end = func() { <-ctx.Done() }
							}
							return rows, nil
						},
						close: func(cleanup context.Context) error {
							if stage == "cleanup" {
								<-cleanup.Done()
							}
							return nil
						},
					}, nil
				}
				_, err := historyResult().projection().check(t.Context(), open, map[string]any{
					"bindings": []any{"customer"}, "order": "ordered", "expected": []any{},
				}, "")
				want, elapsed := "timeout", time.Second
				if stage == "cleanup" {
					want, elapsed = "connection cleanup failed", 1100*time.Millisecond
				}
				if err == nil || err.Error() != want || time.Since(start) != elapsed {
					t.Fatal("expected bounded read and independent cleanup")
				}
			})
		})
	}
}
