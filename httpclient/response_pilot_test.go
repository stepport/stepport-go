package httpclient

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/assertion"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

// Only register these steps in the pilot. A table and a file share the
// same literal rows and never evaluate templates or matchers.
type responsePilot struct{ root string }

func (responsePilot) Name() string { return "responsepilot" }

func (p responsePilot) Register(r *stepport.Registry) error {
	r.Step(stepport.Step{
		ID: "responsepilot.table", Pattern: "the selected response should satisfy",
		Usage:   "Check a table against the selected response.",
		Example: "the selected response should satisfy",
	}, func(ctx context.Context, args stepport.Arguments) error {
		table := args.Table
		if table == nil || len(table.Rows) < 2 || args.DocString != nil {
			return errors.New("expected a response table")
		}
		var rows []any
		for i, row := range table.Rows {
			if len(row.Cells) != 3 {
				return fmt.Errorf("table line %d requires three cells", i+1)
			}
			a, b, c := row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value
			if i == 0 {
				if a != "property" || b != "comparison" || c != "expected" {
					return errors.New("invalid response table headings")
				}
				continue
			}
			rows = append(rows, []any{a, b, c})
		}
		return checkPilotResponse(ctx, "table", rows)
	})
	r.Step(stepport.Step{
		ID: "responsepilot.file", Pattern: "the selected response should satisfy {string}",
		Usage:   "Check one literal file against the selected response.",
		Example: `the selected response should satisfy "receipt.json"`,
	}, func(ctx context.Context, args stepport.Arguments) error {
		if args.Table != nil || args.DocString != nil {
			return errors.New("a response file cannot take an inline argument")
		}
		return checkPilotFile(ctx, p.root, args.Values[0])
	})
	return nil
}

func checkPilotFile(ctx context.Context, root, name string) error {
	if !fs.ValidPath(name) || !strings.HasSuffix(name, ".json") {
		return errors.New("invalid response expectation path")
	}
	value, err := fixture.Structured(root, name)
	if err != nil {
		return errors.New("cannot load response expectation")
	}
	rows, _ := value.([]any)
	return checkPilotResponse(ctx, "file", rows)
}

type responseRule struct {
	kind, selector string
	comparison     bound
	limit          int64
	literal        any
}

func matchesResponseLiteral(want, got any) bool {
	return (assertion.Comparison{Literal: true}).Match(want, got) == nil
}

func parseResponseRule(row any) (responseRule, bool) {
	cells, ok := row.([]any)
	if !ok || len(cells) != 3 {
		return responseRule{}, false
	}
	property, _ := cells[0].(string)
	op, _ := cells[1].(string)
	expected, ok := cells[2].(string)
	rule := responseRule{kind: property, comparison: bound(op)}
	if !ok || rule.comparison != exact && rule.comparison != minimum && rule.comparison != maximum {
		return rule, false
	}
	switch {
	case property == "status" || property == "bytes":
		n, err := strconv.ParseUint(expected, 10, 63)
		if err != nil || property == "status" && (rule.comparison != exact || n < 100 || n > 599) {
			return rule, false
		}
		rule.limit = int64(n)
	case property == "completion" || property == "first body byte":
		duration, err := time.ParseDuration(expected)
		if err != nil || expected == "0" || strings.HasPrefix(expected, "-") || strings.HasPrefix(expected, "+") || rule.comparison == exact {
			return rule, false
		}
		rule.limit = int64(duration)
	case strings.HasPrefix(property, "header "):
		rule.kind, rule.selector = "header", strings.TrimPrefix(property, "header ")
		if rule.comparison != exact || !httpconfig.Token(rule.selector) || !httpconfig.HeaderValue(expected) {
			return rule, false
		}
		rule.literal = expected
	case strings.HasPrefix(property, "field "):
		rule.kind, rule.selector = "field", strings.TrimPrefix(property, "field ")
		if _, err := stepport.JSONPath(nil, rule.selector); err != nil || rule.comparison != exact {
			return rule, false
		}
		want, err := fixture.Decode([]byte(expected))
		// The JSON decoder preserves all numbers. Comparing the literal to
		// itself also checks the comparator's limits in nested objects.
		if err != nil || !matchesResponseLiteral(want, want) {
			return rule, false
		}
		rule.literal = want
	default:
		return rule, false
	}
	return rule, true
}

// Compile every row before consulting even the first response property.
func checkPilotResponse(ctx context.Context, source string, rows []any) error {
	if len(rows) == 0 || len(rows) > 32 {
		return fmt.Errorf("%s requires 1 to 32 response rows", source)
	}
	rules := make([]responseRule, len(rows))
	for i, row := range rows {
		rule, ok := parseResponseRule(row)
		if !ok {
			return fmt.Errorf("%s row %d is invalid", source, i+1)
		}
		rules[i] = rule
	}
	selected := ctx.Value(stateKey{}).(*state).last
	if selected.status == 0 {
		return errors.New("no selected HTTP response")
	}
	for i, rule := range rules {
		if reason := rule.failure(selected); reason != "" {
			return fmt.Errorf("%s row %d: %s %s", source, i+1, rule.kind, reason)
		}
	}
	return nil
}

func (rule responseRule) failure(selected response) string {
	var measured int64
	switch rule.kind {
	case "header":
		values := selected.header.Values(rule.selector)
		if len(values) != 1 {
			return "requires one value"
		}
		if values[0] != rule.literal {
			return "mismatch"
		}
		return ""
	case "field":
		document, err := fixture.Decode(selected.body)
		if err != nil {
			return "requires JSON"
		}
		values, err := stepport.JSONPath(document, rule.selector)
		if err != nil || len(values) != 1 {
			return "requires one value"
		}
		if !matchesResponseLiteral(rule.literal, values[0]) {
			return "mismatch"
		}
		return ""
	case "status":
		measured = int64(selected.status)
	case "bytes":
		measured = int64(len(selected.body))
	default:
		d, err := selected.duration(rule.kind)
		if err != nil {
			return "unavailable"
		}
		measured = int64(d)
	}
	if !rule.comparison.accepts(measured, rule.limit) {
		return "mismatch"
	}
	return ""
}
