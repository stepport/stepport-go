package main

import (
	"crypto/sha256"
	"path"

	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/s3match"
)

// Record only the fields a successful comparison could make available.
// The actual key, metadata values and response body remain unknown.
type s3Selection struct {
	json     bool
	metadata map[string]bool
}

// Only the Go suite knows the binding, its object limit and the reader's
// permissions. The CLI can validate every local file without an SDK client.
func (c *strictChecker) s3(id string, values []string) strictIssue {
	name := values[0]
	if !storageName.MatchString(name) {
		return strictIssue{message: "expected an S3 binding name with 1 to 63 identifier characters"}
	}
	if id == "s3.capture" {
		return c.s3Capture(name, values[1], values[2])
	}
	delete(c.s3Objects, name)
	if id == "s3.waitMatch" {
		if _, err := s3match.ParseTimeout(values[2]); err != nil {
			return strictIssue{message: err.Error()}
		}
	}
	const verify = "run the registered Go suite to verify the S3 binding, exact key, permissions"
	if id == "s3.match" || id == "s3.waitMatch" {
		d, err := s3match.Load(c.root, values[1])
		if err != nil {
			return strictIssue{message: err.Error()}
		}
		if msg := c.s3Fixture(d); msg != "" {
			return strictIssue{message: msg}
		}
		if c.strict {
			selected := s3Selection{json: d.JSON != "", metadata: make(map[string]bool, len(d.Metadata))}
			for key := range d.Metadata {
				selected.metadata[key] = true
			}
			c.s3Objects[name] = selected
		}
		return strictIssue{deferred: true, message: verify + ", byte limit, object availability and contents"}
	}
	return strictIssue{deferred: true, message: verify + " and object availability"}
}

func (c *strictChecker) s3Capture(name, path, key string) strictIssue {
	source, field, err := s3match.CapturePath(path)
	if err != nil {
		return strictIssue{message: err.Error()}
	}
	if !storageKey(key) {
		return strictIssue{message: "expected a top-level scenario key for capture"}
	}
	if c.strict {
		selected, ok := c.s3Objects[name]
		if !ok {
			return strictIssue{message: "match this S3 object in the same scenario before capture"}
		}
		if source == "body" && !selected.json {
			return strictIssue{message: "compare a JSON body before capturing an S3 body field"}
		}
		if source == "metadata" && !selected.metadata[field] {
			return strictIssue{message: "select this metadata name in the S3 descriptor before capture"}
		}
		c.keys[key] = true
	}
	return strictIssue{deferred: true, message: "run the registered Go suite to select one non-null field from the verified S3 object"}
}

func (c *strictChecker) s3Fixture(d s3match.Descriptor) string {
	if c.strict {
		for _, value := range d.Metadata {
			if msg := c.references(value); msg != "" {
				return "S3 metadata: " + msg
			}
		}
		if d.LengthFrom != nil {
			if msg := c.references(*d.LengthFrom); msg != "" {
				return "S3 length template: " + msg
			}
		}
	}
	// Raw bytes are literal, even when they look like placeholders.
	if d.JSON == "" {
		if c.strict {
			// A successful read must have this exact size. With a nil
			// lookup, substitutions contribute zero to the minimum length
			// and a digest derived from dynamic text stays unresolved.
			resolved, err := d.Resolve(nil, len(d.Bytes))
			if err != nil {
				return "S3 length template exceeds the local bytes fixture size"
			}
			if resolved.SHA256 != nil && sha256.Sum256(d.Bytes) != *resolved.SHA256 {
				return "S3 SHA-256 does not match the local bytes fixture"
			}
		}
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
		if msg := c.template(doc); msg != "" {
			return "S3 body fixture: " + msg
		}
	}
	return ""
}
