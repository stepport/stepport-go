package postgresql

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stepport/stepport-go"
)

const readerURL = "postgres://reader:private@127.0.0.1/payments?sslmode=disable"

func TestRegistration(t *testing.T) {
	cfg, err := readerConfig(readerURL + "&default_transaction_read_only=off&default_query_exec_mode=simple_protocol")
	if err != nil || cfg.RuntimeParams["default_transaction_read_only"] != "on" ||
		cfg.RuntimeParams["statement_timeout"] != "1s" || cfg.DefaultQueryExecMode != pgx.QueryExecModeDescribeExec {
		t.Fatal("the URL must not override read-only or bound execution")
	}
	q := Query{Name: "one", SQL: "SELECT $1::uuid AS id", Bindings: []Type{UUID}, Columns: map[string]Type{"id": UUID}}
	ext := New(readerURL, q)
	for _, invalid := range []stepport.Extension{
		New("postgres://reader:private@host", q),
		New(readerURL+"&connect_timeout=private", q),
		New(readerURL), New(readerURL, q, q),
		New(readerURL, Query{Name: "one", SQL: "DELETE FROM private", Columns: q.Columns}),
		New(readerURL, Query{Name: "one", SQL: q.SQL, Bindings: []Type{"private"}, Columns: q.Columns}),
		New(readerURL, Query{Name: "one", SQL: q.SQL, Columns: map[string]Type{"private name": Text}}),
	} {
		s := stepport.New()
		s.Use(invalid)
		if err := s.Validate(); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("expected a redacted registration error")
		}
	}
	q.Bindings[0], q.Columns["id"] = "invalid", "invalid"
	s := stepport.New()
	s.Use(ext)
	if err := s.Validate(); err != nil {
		t.Fatalf("registration should own a copy of the contract: %v", err)
	}
}

func TestRejectBeforeConnecting(t *testing.T) {
	q := Query{Name: "one", Bindings: []Type{UUID}, Columns: map[string]Type{"amount": BigInt}}
	open := func(context.Context) (connection, error) {
		t.Fatal("invalid fixture reached the database")
		return nil, nil
	}
	valid := []any{"00000000-0000-4000-8000-000000000001"}
	want := map[string]any{"amount": json.Number("1250")}
	for _, doc := range []map[string]any{
		{"expected": want},
		{"bindings": []any{"invalid-private"}, "expected": want},
		{"bindings": []any{nil}, "expected": want},
		{"bindings": valid, "expected": want, "sql": "private"},
		{"bindings": valid, "expected": map[string]any{"amount": "1250"}},
		{"bindings": valid, "expected": map[string]any{"amount": json.Number("9223372036854775808")}},
		{"bindings": valid, "expected": map[string]any{"amount": json.Number("1.5")}},
		{"bindings": valid, "expected": map[string]any{"private": int64(1250)}},
		{"bindings": valid, "expected": map[string]any{"amount": 1250, "other": 1}},
	} {
		if err := q.check(t.Context(), open, doc); err == nil || !strings.HasPrefix(err.Error(), "invalid ") ||
			strings.Contains(err.Error(), "private") {
			t.Fatal("expected a redacted fixture error")
		}
	}
}

func TestTypedProjection(t *testing.T) {
	q := Query{Columns: map[string]Type{"a": BigInt, "b": BigInt}}
	minimum, ok := BigInt.value(json.Number("-9223372036854775808"))
	if !ok || minimum != int64(math.MinInt64) {
		t.Fatal("expected exact int64 conversion")
	}
	upper, ok := UUID.value("ABBBBBBB-BBBB-4BBB-8BBB-BBBBBBBBBBBB")
	lower, _ := UUID.value("abbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")
	if !ok || upper != lower {
		t.Fatal("expected UUID comparison by value")
	}
	fields := []pgconn.FieldDescription{{Name: "b", DataTypeOID: pgtype.Int8OID}, {Name: "a", DataTypeOID: pgtype.Int8OID}}
	want := map[string]any{"a": int64(1), "b": minimum}
	values := []any{minimum, int64(1)}
	if !q.matches(fields, values, want) || q.matches(fields[:1], values[:1], want) {
		t.Fatal("expected exactly the registered projection in any order")
	}
	fields[0].DataTypeOID = pgtype.Int4OID
	if q.matches(fields, values, want) {
		t.Fatal("accepted an unexpected PostgreSQL type")
	}
	fields[0], values[0] = fields[1], values[1]
	if q.matches(fields, values, want) {
		t.Fatal("accepted two columns with the same name")
	}
}

func TestInvalidStepInputs(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "stepport.yaml")
	if err := os.WriteFile(cfg, []byte("fixtures: "+dir), 0600); err != nil {
		t.Fatal(err)
	}
	q := Query{Name: "one", SQL: "SELECT $1::uuid AS id", Bindings: []Type{UUID}, Columns: map[string]Type{"id": UUID}}
	s := stepport.New(stepport.WithConfig(cfg))
	s.Use(New(readerURL, q))
	for _, tc := range []struct{ name, suffix, want string }{
		{"private-query", "", "unregistered PostgreSQL query"},
		{"one", "", "one: invalid fixture"},
		{"one", "\n      | name |\n      | private |", "expected only a query name and fixture path"},
	} {
		var failure error
		runner := godog.TestSuite{
			ScenarioInitializer: func(sc *godog.ScenarioContext) {
				s.Register(sc)
				sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
					failure = err
					return ctx, nil
				})
			},
			Options: &godog.Options{
				Strict: true, Output: new(strings.Builder), Format: "progress",
				FeatureContents: []godog.Feature{{Name: "read.feature", Contents: []byte(
					"Feature: Read\n  Scenario: Check\n    Then the PostgreSQL query \"" + tc.name +
						"\" should return one row using \"private.json\"" + tc.suffix + "\n")}},
			},
		}
		if runner.Run() == 0 || failure == nil || !strings.HasSuffix(failure.Error(), tc.want) || strings.Contains(failure.Error(), "private") {
			t.Fatal("expected only the safe step diagnostic")
		}
	}
}
