// Package cataloguetest describes the optional grammar used by offline tooling and tests.
// It has no dependency on StepPort or a provider driver.
package cataloguetest

import (
	"fmt"
	"slices"
	"strings"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go/internal/pattern"
)

// Contract is the grammar section of an optional owner's portable examples.
type Contract struct {
	Step            Form
	AdditionalSteps []Form
	StepCases       []Case
}

type Case struct{ Text, Expected string }

type Form struct {
	ID, Pattern, Example string
	Argument             string
	Columns              []string
	ExampleTable         [][]string
	ExampleDoc           map[string]string
}

// Forms keeps the v0.6.0 operation first without mutating the input.
func (c Contract) Forms() []Form {
	return append([]Form{c.Step}, c.AdditionalSteps...)
}

// Validate checks the portable data before comparing it with a Go suite.
func (c Contract) Validate(owner string) error {
	ids, patterns := map[string]bool{}, map[string]bool{}
	for _, f := range c.Forms() {
		name, suffix, ok := strings.Cut(f.ID, ".")
		if !ok || name != owner || strings.TrimSpace(suffix) == "" || ids[f.ID] || patterns[f.Pattern] {
			return fmt.Errorf("%s: expected a unique %s step ID and pattern", f.ID, owner)
		}
		ids[f.ID], patterns[f.Pattern] = true, true
		re, err := pattern.Compile(f.Pattern)
		if err != nil || strings.TrimSpace(f.Example) == "" || !re.MatchString(f.Example) {
			return fmt.Errorf("%s: invalid pattern or example", f.ID)
		}
		if !slices.Contains(c.StepCases, Case{Text: f.Example, Expected: f.ID}) {
			return fmt.Errorf("%s: missing matching case for the published example", f.ID)
		}
		if !f.validArgument() {
			return fmt.Errorf("%s: invalid example argument", f.ID)
		}
	}
	return nil
}

func (f Form) validArgument() bool {
	switch f.Argument {
	case "":
		return f.Columns == nil && f.ExampleTable == nil && f.ExampleDoc == nil
	case "doc":
		_, media := f.ExampleDoc["mediaType"]
		_, content := f.ExampleDoc["content"]
		return f.Columns == nil && f.ExampleTable == nil && media && content && len(f.ExampleDoc) == 2
	case "table":
		if f.ExampleDoc != nil || len(f.Columns) == 0 || len(f.ExampleTable) < 2 || !slices.Equal(f.Columns, f.ExampleTable[0]) {
			return false
		}
		for _, column := range f.Columns {
			if strings.TrimSpace(column) == "" {
				return false
			}
		}
		for _, row := range f.ExampleTable {
			if len(row) != len(f.Columns) {
				return false
			}
		}
		return true
	}
	return false
}

// ExampleMatch checks the shape even for a use with different argument values.
// Only a verbatim use of the full example counts towards coverage.
func (f Form) ExampleMatch(step *godog.Step) (bool, error) {
	arg := step.Argument
	exact := step.Text == f.Example
	switch {
	case f.Argument == "" && arg == nil:
		return exact, nil
	case f.Argument == "doc" && arg != nil && arg.DocString != nil && arg.DataTable == nil:
		doc := arg.DocString
		return exact && doc.MediaType == f.ExampleDoc["mediaType"] && doc.Content == f.ExampleDoc["content"], nil
	case f.Argument == "table" && arg != nil && arg.DataTable != nil && arg.DocString == nil:
		rows := arg.DataTable.Rows
		if len(rows) < 2 {
			return false, fmt.Errorf("%s: expected table data", f.ID)
		}
		exact = exact && len(rows) == len(f.ExampleTable)
		for i, row := range rows {
			if len(row.Cells) != len(f.Columns) {
				return false, fmt.Errorf("%s: wrong table width", f.ID)
			}
			for j, cell := range row.Cells {
				if i == 0 && cell.Value != f.Columns[j] {
					return false, fmt.Errorf("%s: unexpected column", f.ID)
				}
				exact = exact && cell.Value == f.ExampleTable[i][j]
			}
		}
		return exact, nil
	default:
		return false, fmt.Errorf("%s: unexpected argument shape", f.ID)
	}
}
