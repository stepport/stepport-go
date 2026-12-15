// Package postgresql checks one typed row from a registered read-only query.
package postgresql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stepport/stepport-go"
)

// Type describes a non-null parameter or result column.
type Type string

const (
	UUID   Type = "uuid"
	BigInt Type = "bigint"
	Text   Type = "text"
)

// Query fixes the SQL and its type contract in Go. Bindings are ordered by
// PostgreSQL parameter number, starting at $1. Columns use exact result names.
type Query struct {
	Name, SQL string
	Bindings  []Type
	Columns   map[string]Type
}

type extension struct {
	url     string
	queries []Query
}

// New registers queries for a dedicated reader on the primary database.
// Validation is offline. Each assertion opens and closes its own connection.
func New(readerURL string, queries ...Query) stepport.Extension {
	defs := slices.Clone(queries)
	for i, q := range defs {
		defs[i].Bindings = slices.Clone(q.Bindings)
		defs[i].Columns = maps.Clone(q.Columns)
	}
	return extension{readerURL, defs}
}

func (extension) Name() string { return "postgresql" }

func (e extension) Register(r *stepport.Registry) error {
	cfg, err := readerConfig(e.url)
	if err != nil {
		return err
	}
	if len(e.queries) == 0 {
		return errors.New("expected at least one PostgreSQL query")
	}
	queries := make(map[string]Query, len(e.queries))
	for _, q := range e.queries {
		if _, exists := queries[q.Name]; exists || !q.valid() {
			return errors.New("expected unique query names, a fixed SELECT and supported types")
		}
		queries[q.Name] = q
	}
	open := func(ctx context.Context) (connection, error) { return pgx.ConnectConfig(ctx, cfg) }
	r.Step(stepport.Step{
		ID: "postgresql.row", Pattern: "the PostgreSQL query {string} should return one row using {string}",
		Usage:   "Compare exactly one row with a fixture containing bindings and expected columns.",
		Example: `the PostgreSQL query "paymentByCustomer" should return one row using "postgresql/payment.json"`,
	}, func(ctx context.Context, args stepport.Arguments) error {
		q, ok := queries[args.Values[0]]
		if !ok {
			return errors.New("unregistered PostgreSQL query")
		}
		sc, _ := stepport.FromContext(ctx)
		if args.DocString != nil || args.Table != nil {
			return errors.New("expected only a query name and fixture path")
		}
		fixture, err := sc.Load(args.Values[1])
		if err != nil {
			return fmt.Errorf("%s: invalid fixture", q.Name)
		}
		if err := q.check(ctx, open, fixture.Value); err != nil {
			return fmt.Errorf("%s: %w", q.Name, err)
		}
		return nil
	})
	return nil
}

func readerConfig(raw string) (*pgx.ConnConfig, error) {
	invalid := errors.New("expected a PostgreSQL reader URL with host, user and database")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") ||
		u.Hostname() == "" || u.User.Username() == "" || strings.Trim(u.Path, "/") == "" || u.Fragment != "" {
		return nil, invalid
	}
	cfg, err := pgx.ParseConfig(raw)
	if err != nil {
		return nil, invalid
	}
	// The extended protocol accepts a single statement and binds values
	// separately. Its implicit transaction must be read-only on the server.
	cfg.DefaultQueryExecMode = pgx.QueryExecModeDescribeExec
	cfg.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.RuntimeParams["statement_timeout"] = readBudget.String()
	return cfg, nil
}

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)

func (q Query) valid() bool {
	words := strings.Fields(q.SQL)
	if !identifier.MatchString(q.Name) || len(words) < 2 || !strings.EqualFold(words[0], "SELECT") || len(q.Columns) == 0 {
		return false
	}
	for _, kind := range q.Bindings {
		if kind.oid() == 0 {
			return false
		}
	}
	for name, kind := range q.Columns {
		if !identifier.MatchString(name) || kind.oid() == 0 {
			return false
		}
	}
	return true
}

// Convert fixture values to the native types returned by pgx.Rows.Values.
func (kind Type) value(input any) (any, bool) {
	switch kind {
	case UUID:
		s, ok := input.(string)
		if ok && len(s) == 36 {
			id, err := uuid.Parse(s)
			return [16]byte(id), err == nil
		}
	case BigInt:
		switch n := input.(type) {
		case json.Number:
			i, err := n.Int64()
			return i, err == nil
		case int:
			return int64(n), true
		case int64:
			return n, true
		}
	case Text:
		s, ok := input.(string)
		return s, ok
	}
	return nil, false
}

func (q Query) check(ctx context.Context, open connect, fixture any) error {
	doc, _ := fixture.(map[string]any)
	params, ok := doc["bindings"].([]any)
	if len(doc) != 2 || !ok || len(params) != len(q.Bindings) {
		return errors.New("invalid bindings")
	}
	args := make([]any, len(params))
	for i, kind := range q.Bindings {
		if args[i], ok = kind.value(params[i]); !ok {
			return errors.New("invalid bindings")
		}
	}
	expected, _ := doc["expected"].(map[string]any)
	if len(expected) != len(q.Columns) {
		return errors.New("invalid expected row")
	}
	want := make(map[string]any, len(expected))
	for name, kind := range q.Columns {
		if want[name], ok = kind.value(expected[name]); !ok {
			return errors.New("invalid expected row")
		}
	}
	return q.read(ctx, open, args, want)
}
