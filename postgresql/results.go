package postgresql

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/stepport/stepport-go"
)

// Reader specifies the dedicated read-only connection. Queries optionally
// registers the original one-row assertions alongside complete results.
type Reader struct {
	URL     string
	Queries []Query
}

// Result describes one complete projection. Only the listed columns accept
// SQL NULL. Bindings retain Query's non-null UUID, BigInt and Text contract.
// MaxRows defaults to 100 (maximum 1000). MaxBytes counts the text-format
// field payloads across all returned rows, default 1 MiB (maximum 4 MiB).
type Result struct {
	Query
	Nullable          []string
	MaxRows, MaxBytes int
}

type resultsExtension struct {
	reader  Reader
	results []Result
}

// NewResults registers one or more complete result sets. Registration is
// offline. Each assertion runs its fixed SELECT once on a fresh connection.
func NewResults(reader Reader, results ...Result) stepport.Extension {
	reader.Queries = cloneQueries(reader.Queries)
	defs := slices.Clone(results)
	for i := range defs {
		d := &defs[i]
		d.Columns = maps.Clone(d.Columns)
		d.Bindings = slices.Clone(d.Bindings)
		d.Nullable = slices.Clone(d.Nullable)
		if d.MaxRows == 0 {
			d.MaxRows = 100
		}
		if d.MaxBytes == 0 {
			d.MaxBytes = 1 << 20
		}
	}
	return resultsExtension{reader, defs}
}

func (resultsExtension) Name() string { return "postgresql" }

func (e resultsExtension) Register(r *stepport.Registry) error {
	cfg, err := resultConfig(e.reader.URL)
	if err != nil {
		return err
	}
	if len(e.results) == 0 {
		return errors.New("expected at least one PostgreSQL result")
	}
	names := make(map[string]bool)
	if len(e.reader.Queries) > 0 {
		if err := New(e.reader.URL, e.reader.Queries...).Register(r); err != nil {
			return err
		}
		for _, q := range e.reader.Queries {
			names[q.Name] = true
		}
	}
	definitions := make(map[string]projection, len(e.results))
	for _, d := range e.results {
		if names[d.Name] || !d.valid() {
			return errors.New("invalid or duplicate PostgreSQL result")
		}
		names[d.Name] = true
		definitions[d.Name] = d.projection()
	}
	open := func(ctx context.Context) (connection, error) { return pgx.ConnectConfig(ctx, cfg) }
	r.Step(stepport.Step{
		ID: "postgresql.rows", Pattern: "the PostgreSQL query {string} should return rows using {string}",
		Usage:   "Compare every row with an ordered or unordered fixture, including an empty result.",
		Example: `the PostgreSQL query "paymentHistory" should return rows using "postgresql/history.json"`,
	}, func(ctx context.Context, args stepport.Arguments) error {
		d, ok := definitions[args.Values[0]]
		if !ok {
			return errors.New("unregistered PostgreSQL query")
		}
		if args.DocString != nil || args.Table != nil {
			return errors.New("expected only a query name and fixture path")
		}
		sc, _ := stepport.FromContext(ctx)
		fixture, err := sc.Load(args.Values[1])
		if err != nil {
			return fmt.Errorf("%s: invalid fixture", d.Name)
		}
		if err := d.check(ctx, open, fixture.Value); err != nil {
			return fmt.Errorf("%s: %w", d.Name, err)
		}
		return nil
	})
	return nil
}

const (
	maxColumns     = 64
	maxResultBytes = 4 << 20
)

func resultConfig(raw string) (*pgx.ConnConfig, error) {
	cfg, err := readerConfig(raw)
	if err != nil {
		return nil, err
	}
	// Text results preserve exact decimal and JSON tokens. Pin the server's
	// date/time output and cap a single protocol message before allocation.
	setParam(cfg, "DateStyle", "ISO, YMD")
	setParam(cfg, "TimeZone", "UTC")
	setParam(cfg, "client_encoding", "UTF8")
	cfg.MaxProtocolMessageBodyLen = maxResultBytes + 2 + 4*maxColumns
	return cfg, nil
}

func (d Result) valid() bool {
	if !d.validProjection(Type.resultOID) || len(d.Columns) > maxColumns ||
		d.MaxRows < 1 || d.MaxRows > 1000 || d.MaxBytes < 1 || d.MaxBytes > maxResultBytes {
		return false
	}
	for i, name := range d.Nullable {
		if _, ok := d.Columns[name]; !ok || slices.Contains(d.Nullable[:i], name) {
			return false
		}
	}
	return true
}

type projection struct {
	Result
	names []string
}

func (d Result) projection() projection {
	return projection{d, slices.Sorted(maps.Keys(d.Columns))}
}

type expectedResult struct {
	ordered bool
	rows    [][]string
}

func (d projection) expectation(doc map[string]any) (expectedResult, error) {
	order, _ := doc["order"].(string)
	data, ok := doc["expected"].([]any)
	if !ok || len(doc) != 3 || (order != "ordered" && order != "unordered") {
		return expectedResult{}, errors.New("invalid expected rows")
	}
	if len(data) > d.MaxRows {
		return expectedResult{}, errors.New("row limit")
	}
	want := expectedResult{ordered: order == "ordered", rows: make([][]string, len(data))}
	// A small fixture may reference a large scenario value many times.
	// Bound retained comparison keys independently of the wire-byte budget.
	remaining := maxResultBytes
	for i, item := range data {
		row, _ := item.(map[string]any)
		if len(row) != len(d.names) {
			return expectedResult{}, fmt.Errorf("invalid expected row %d", i+1)
		}
		values := make([]string, len(d.names))
		for j, name := range d.names {
			input, exists := row[name]
			if text, ok := input.(string); ok && d.Columns[name] == Text && len(text) > remaining {
				return expectedResult{}, errors.New("expected byte limit")
			}
			cell, valid := d.Columns[name].expectedCell(input, slices.Contains(d.Nullable, name))
			if !exists || !valid {
				return expectedResult{}, fmt.Errorf("invalid expected row %d column %s", i+1, name)
			}
			remaining -= len(cell)
			if remaining < 0 {
				return expectedResult{}, errors.New("expected byte limit")
			}
			values[j] = cell
		}
		want.rows[i] = values
	}
	return want, nil
}

func (d projection) check(ctx context.Context, open connect, fixture any) error {
	doc, _ := fixture.(map[string]any)
	args, err := d.arguments(doc)
	if err != nil {
		return err
	}
	want, err := d.expectation(doc)
	if err != nil {
		return err
	}
	params := append([]any{pgx.QueryResultFormats{pgx.TextFormatCode}}, args...)
	return d.readQuery(ctx, open, params, func(ctx context.Context, rows pgx.Rows) error {
		return d.compareRows(ctx, rows, want)
	})
}
