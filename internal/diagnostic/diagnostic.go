// Package diagnostic carries safe facts alongside the existing library errors.
// Never parse an error message or include input strings in these facts.
package diagnostic

import "errors"

type Category string

const (
	Mismatch    Category = "mismatch"
	Unavailable Category = "unavailable"
	Selection   Category = "selection"
	Reference   Category = "unresolved_reference"
	Transport   Category = "transport"
)

type Comparison struct {
	Expected int64  `json:"expected"`
	Actual   int64  `json:"actual"`
	Unit     string `json:"unit"`
	Relation string `json:"relation"`
}

type Facts struct {
	Category Category `json:"category"`
	*Comparison
}

type failure struct {
	cause error
	facts Facts
}

func (e *failure) Error() string         { return e.cause.Error() }
func (e *failure) Unwrap() error         { return e.cause }
func (e *failure) SafeDiagnostic() Facts { return e.facts }

func Mark(category Category, err error) error {
	return &failure{err, Facts{Category: category}}
}

// Compare takes fixed unit and relation labels and observed numeric evidence.
// Durations use ns for the client and ms for the provider's journal.
func Compare(err error, unit, relation string, expected, actual int64) error {
	return &failure{err, Facts{Mismatch, &Comparison{expected, actual, unit, relation}}}
}

func From(err error) Facts {
	var source interface{ SafeDiagnostic() Facts }
	if errors.As(err, &source) {
		return source.SafeDiagnostic()
	}
	return Facts{}
}
