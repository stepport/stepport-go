package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/stepport/stepport-go/internal/diagnostic"
)

// Only checked source coordinates, built-in IDs, fixed labels and numeric
// evidence may cross this boundary. Never serialize the underlying error.
type failureReport struct {
	File        string `json:"file,omitempty"`
	Line        int64  `json:"line,omitempty"`
	ExamplesRow int64  `json:"examples_row,omitempty"`
	Step        string `json:"step,omitempty"`
	Operation   string `json:"operation"`
	diagnostic.Facts
	Hint          string `json:"hint"`
	Cancelled     bool   `json:"cancelled,omitempty"`
	CleanupFailed bool   `json:"cleanup_failed,omitempty"`
	OutputFailed  bool   `json:"output_failed,omitempty"`
}

func (r *failureReport) Error() string {
	// All fields are plain strings, integers and booleans.
	data, _ := json.Marshal(r)
	return string(data)
}

func (s sourceStep) report(operation string, facts diagnostic.Facts, hint string) *failureReport {
	return &failureReport{
		File: s.file, Line: s.line, ExamplesRow: s.row, Step: s.id,
		Operation: operation, Facts: facts, Hint: hint,
	}
}

func (s sourceStep) validationReport() *failureReport {
	if s.id == "" {
		return s.report("match step", diagnostic.Facts{Category: "unknown_step"}, "Search built-in patterns with stepport steps.")
	}
	return s.report("check arguments", diagnostic.Facts{Category: "argument"}, "Check the example with stepport steps "+s.id+".")
}

func (s sourceStep) executionReport(cause error) *failureReport {
	facts := diagnostic.From(cause)
	op := "execute step"
	hint := "Check the example and prerequisites with stepport steps " + s.id + "."
	switch facts.Category {
	case diagnostic.Reference:
		op, hint = "resolve reference", "Check fixture paths, aliases and earlier captures with stepport check --strict."
	case diagnostic.Transport:
		op, hint = "exchange HTTP data", "Check service availability and the configured timeout."
	case diagnostic.Selection:
		op, hint = "select result", "Check the previous operation and select an existing result before asserting."
		switch s.id {
		case "httpclient.namedStatus", "httpclient.select":
			hint = "Name the request before sending and check that it completed with a response."
		case "httpclient.status":
			hint = "Send a buffered request or select a completed response with httpclient.select."
		case "httpclient.eventType", "httpclient.eventID":
			hint = "Read a complete event with httpclient.nextEvent on the same SSE stream."
		case "httpclient.downloadSaveHeader":
			hint = "Complete the download and choose a header with exactly one value."
		}
	case diagnostic.Unavailable:
		op, hint = "read evidence", "Check that the selected operation recorded the required evidence."
	case diagnostic.Mismatch:
		op = "compare result"
		switch s.id {
		case "httpclient.status":
			op, hint = "compare response status", "Check the selected response and the service's expected status."
		case "httpclient.namedStatus":
			op, hint = "compare named status", "Check which completed request was given this name."
		case "httpmock.spacingMinimum", "httpmock.spacingMaximum":
			op, hint = "compare attempt start times", "Check consecutive starts on the same provider clock."
		}
	default:
		facts.Category = "step"
	}
	return s.report(op, facts, hint)
}

// A failure can occur before the first step or after the last one. Retain
// both the assertion and any independent cleanup or cancellation outcome.
func detailedError(selected *selection, results []scenarioResult, err error) *failureReport {
	var report *failureReport
	if errors.As(err, &report) {
		return report
	}
	if selected == nil {
		return sourceStep{}.report("validate features", diagnostic.Facts{Category: "validation"}, "Check feature paths, syntax and the tag selection.")
	}
	if len(results) > 0 && len(results) <= len(selected.scenarios) {
		last := results[len(results)-1]
		report = last.report
		if report == nil {
			source := selected.scenarios[len(results)-1]
			report = sourceStep{file: source.file, line: source.line}.report("execute scenario", diagnostic.Facts{Category: "execution"}, "Check the scenario and test services.")
		}
		if last.cleanupFailed {
			report.CleanupFailed = true
			if last.report == nil {
				report.Category = "cleanup"
				report.Operation = "clean up scenario"
			}
		}
		report.Cancelled = last.cancelled || errors.Is(err, context.Canceled)
		return report
	}
	report = sourceStep{}.report("execute scenarios", diagnostic.Facts{Category: "execution"}, "Check the runner and test services.")
	report.Cancelled = errors.Is(err, context.Canceled)
	return report
}
