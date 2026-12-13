package stepport

import (
	"errors"
	"fmt"
	"strings"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go/internal/fixture"
)

// Resource holds a rendered input. JSON and YAML use scenario value types.
// XML and text are strings. A table is an array of row objects.
type Resource struct {
	Format string // json, yaml, xml, text or table
	Value  any
}

// Load resolves a file beneath the suite's configured fixture directory.
func (s *Scenario) Load(name string) (Resource, error) {
	format, value, err := fixture.Load(s.fixtures, name, s.lookup)
	if err != nil {
		return Resource{}, s.protect(err)
	}
	return Resource{format, value}, nil
}

// Inline reads exactly one Doc String or Data Table from a step.
func (s *Scenario) Inline(args Arguments) (Resource, error) {
	if (args.DocString == nil) == (args.Table == nil) {
		return Resource{}, errors.New("expected one Doc String or Data Table")
	}
	if doc := args.DocString; doc != nil {
		format, value, err := fixture.Parse(doc.MediaType, []byte(doc.Content), s.lookup)
		if err != nil {
			return Resource{}, s.protect(fmt.Errorf("parse Doc String: %w", err))
		}
		return Resource{format, value}, nil
	}
	rows, err := tableRows(args.Table)
	if err != nil {
		return Resource{}, err
	}
	value, err := s.Render(rows)
	if err != nil {
		return Resource{}, fmt.Errorf("render Data Table: %w", err)
	}
	return Resource{"table", value}, nil
}

// Convert the full table before evaluating any cell. A malformed final row
// must not invoke functions or consume random values in an earlier row.
func tableRows(t *godog.Table) ([]any, error) {
	if len(t.Rows) < 2 || t.Rows[0] == nil || len(t.Rows[0].Cells) == 0 {
		return nil, errors.New("expected a Data Table with headers and at least one data row")
	}
	seen := map[string]bool{}
	headers := t.Rows[0].Cells
	for i, cell := range headers {
		if cell == nil || strings.TrimSpace(cell.Value) == "" || strings.Contains(cell.Value, "$") {
			return nil, fmt.Errorf("invalid Data Table column %d: expected a nonempty, literal header", i+1)
		}
		if seen[cell.Value] {
			return nil, fmt.Errorf("invalid Data Table column %d: duplicate header", i+1)
		}
		seen[cell.Value] = true
	}
	rows := make([]any, 0, len(t.Rows)-1)
	for index, row := range t.Rows[1:] {
		if row == nil || len(row.Cells) != len(headers) {
			return nil, fmt.Errorf("invalid Data Table row %d: expected %d cells", index+2, len(headers))
		}
		fields := make(map[string]any, len(headers))
		for i, cell := range row.Cells {
			if cell == nil {
				return nil, fmt.Errorf("invalid Data Table row %d, column %d: missing cell", index+2, i+1)
			}
			fields[headers[i].Value] = cell.Value
		}
		rows = append(rows, fields)
	}
	return rows, nil
}
