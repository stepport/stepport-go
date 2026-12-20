package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

type junitSuite struct {
	XMLName  xml.Name    `xml:"testsuite"`
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Errors   int         `xml:"errors,attr"`
	Skipped  int         `xml:"skipped,attr"`
	Time     string      `xml:"time,attr"`
	Cases    []junitCase `xml:"testcase"`
}

type junitCase struct {
	Class   string        `xml:"classname,attr"`
	Name    string        `xml:"name,attr"`
	File    string        `xml:"file,attr,omitempty"`
	Line    int64         `xml:"line,attr,omitempty"`
	Time    string        `xml:"time,attr"`
	Failure *junitProblem `xml:"failure,omitempty"`
	Error   *junitProblem `xml:"error,omitempty"`
	Skipped *struct{}     `xml:"skipped,omitempty"`
}

// Some CI readers display the message attribute, others the element text.
type junitProblem struct {
	Message string `xml:"message,attr"`
	Text    string `xml:",chardata"`
}

func problem(message string) *junitProblem {
	return &junitProblem{Message: message, Text: message}
}

func (s *junitSuite) add(c junitCase, elapsed time.Duration) {
	c.Class = s.Name
	c.Time = fmt.Sprintf("%.6f", elapsed.Seconds())
	switch {
	case c.Error != nil:
		s.Errors++
	case c.Failure != nil:
		s.Failures++
	case c.Skipped != nil:
		s.Skipped++
	}
	s.Tests++
	s.Cases = append(s.Cases, c)
}

// A case has one outcome. Infrastructure errors take precedence over a
// simultaneous step failure, but retain the failing step in the message.
func (r scenarioResult) outcome(c *junitCase) {
	var messages []string
	if r.stepFailure != "" {
		messages = append(messages, r.stepFailure)
	}
	if r.cancelled {
		messages = append(messages, "execution cancelled")
	}
	if r.cleanupFailed {
		messages = append(messages, "scenario cleanup failed")
	}
	if r.cancelled || r.cleanupFailed {
		c.Error = problem(strings.Join(messages, ", "))
	} else if r.stepFailure != "" {
		c.Failure = problem(r.stepFailure)
	}
}

func writeJUnit(w io.Writer, selected *selection, results []scenarioResult, runErr error) error {
	suite := junitSuite{Name: "StepPort"}
	// Only use the explicitly constructed CLI report, never a runner error.
	var details *failureReport
	errors.As(runErr, &details)
	message := func(fallback string) string {
		if details != nil {
			return details.Error()
		}
		return fallback
	}
	var total time.Duration
	if selected == nil {
		// The selection is untrusted until the entire preflight succeeds.
		suite.add(junitCase{Name: "validation", Error: problem(message("scenario validation failed"))}, 0)
	} else {
		for i, source := range selected.scenarios {
			c := junitCase{File: source.file, Line: source.line, Name: fmt.Sprintf("%s:%d", source.file, source.line)}
			if i >= len(results) {
				c.Skipped = &struct{}{}
				suite.add(c, 0)
				continue
			}
			result := results[i]
			result.outcome(&c)
			if details != nil {
				if c.Error != nil {
					c.Error = problem(details.Error())
				} else if c.Failure != nil {
					c.Failure = problem(details.Error())
				}
			}
			total += result.elapsed
			suite.add(c, result.elapsed)
		}
		// Cancellation or a runner failure can occur outside scenario hooks.
		// Never emit a green report for a failed command or expose its raw error.
		if runErr != nil && suite.Errors == 0 && suite.Failures == 0 {
			suite.add(junitCase{Name: "execution", Error: problem(message("execution did not complete"))}, 0)
		}
	}
	suite.Time = fmt.Sprintf("%.6f", total.Seconds())
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	return enc.Encode(suite)
}
