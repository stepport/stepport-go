package main

import (
	"path"

	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/s3match"
)

// Only the Go suite knows the binding, its object limit and the reader's
// permissions. The CLI can validate every local file without an SDK client.
func (c *strictChecker) s3(id string, values []string) strictIssue {
	if !storageName.MatchString(values[0]) {
		return strictIssue{message: "expected an S3 binding name with 1 to 63 identifier characters"}
	}
	if id == "s3.waitMatch" {
		if _, err := s3match.ParseTimeout(values[2]); err != nil {
			return strictIssue{message: err.Error()}
		}
	}
	if id == "s3.match" || id == "s3.waitMatch" {
		if msg := c.s3Fixture(values[1]); msg != "" {
			return strictIssue{message: msg}
		}
	}
	return strictIssue{deferred: true, message: "run the registered Go suite to verify the S3 binding and read the exact key"}
}

func (c *strictChecker) s3Fixture(name string) string {
	d, err := s3match.Load(c.root, name)
	if err != nil {
		return err.Error()
	}
	if c.strict {
		for _, value := range d.Metadata {
			if msg := c.references(value); msg != "" {
				return msg
			}
		}
		if d.LengthFrom != nil {
			if msg := c.references(*d.LengthFrom); msg != "" {
				return msg
			}
		}
	}
	// Raw bytes are literal, even when they look like placeholders.
	if d.JSON == "" {
		return ""
	}
	doc, err := fixture.Structured(c.root, d.JSON)
	if err != nil {
		return "expected a local S3 JSON or YAML body fixture of at most 1 MiB"
	}
	if !optionalDocument(doc, true) {
		return "invalid S3 body fixture placeholder or numeric range"
	}
	if !c.assertions.Fixtures[path.Clean(d.JSON)].Literal && !fixtureMatchers(doc, false) {
		return "invalid S3 body fixture matcher"
	}
	if c.strict {
		return c.template(doc)
	}
	return ""
}
