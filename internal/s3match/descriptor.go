// Package s3match validates local object expectations for the CLI and S3 steps.
// It has no dependency on a provider SDK or a running suite.
package s3match

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/fixture"
)

const (
	maxBody     = 64 << 10
	maxMetadata = 2 << 10
)

var (
	token    = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_\x60|~-]+$")
	variable = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]{0,62}$")
)

// Descriptor holds a literal JSON expectation path or the raw bytes of a
// local file. Only metadata values and length source text are templates.
type Descriptor struct {
	ContentType string
	Metadata    map[string]string
	Length      int
	LengthFrom  *string
	JSON        string
	Bytes       []byte
	SHA256      *[sha256.Size]byte

	hashLengthSource bool
}

func structured(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".json", ".yaml", ".yml":
		return !strings.Contains(name, "${")
	}
	return false
}

// Load leaves the JSON body fixture to the suite's matcher or offline
// checker. Read raw files once without formatting or template expansion.
// All reported errors are safe for use in diagnostics.
func Load(root, name string) (Descriptor, error) {
	if !structured(name) {
		return Descriptor{}, errors.New("expected a literal S3 JSON or YAML descriptor")
	}
	raw, err := fixture.Structured(root, name)
	if diagnostic.From(err).Category == diagnostic.Reference {
		return Descriptor{}, errors.New("cannot read the local S3 descriptor under the fixture root")
	}
	obj, _ := raw.(map[string]any)
	_, length := obj["length"]
	_, from := obj["lengthFrom"]
	_, structuredBody := obj["json"]
	_, binary := obj["bytes"]
	meta, _ := obj["metadata"].(map[string]any)
	if err != nil || meta == nil || length == from || structuredBody == binary {
		return Descriptor{}, errors.New("expected S3 contentType, metadata, length or lengthFrom, and json or bytes")
	}
	var d Descriptor
	d.ContentType, _ = obj["contentType"].(string)
	media, _, err := mime.ParseMediaType(d.ContentType)
	if err != nil || !strings.Contains(media, "/") || strings.Contains(d.ContentType, "${") || strings.ContainsAny(d.ContentType, "\r\n") {
		return Descriptor{}, errors.New("expected a literal S3 content type")
	}
	d.Metadata = make(map[string]string)
	size := 0
	for k, value := range meta {
		key := strings.ToLower(k)
		s, ok := value.(string)
		size += len(k) + len(s)
		_, duplicate := d.Metadata[key]
		if !ok || !token.MatchString(k) || strings.HasPrefix(key, "x-amz-meta-") || duplicate || size > maxMetadata {
			return Descriptor{}, errors.New("expected distinct S3 metadata names and string values within 2 KiB")
		}
		d.Metadata[key] = s
	}
	if length {
		n, _ := obj["length"].(json.Number)
		size, err := strconv.ParseUint(string(n), 10, 32)
		if err != nil || size > maxBody {
			return Descriptor{}, errors.New("expected an S3 byte length from 0 to 65536")
		}
		d.Length = int(size)
	} else {
		file, _ := obj["lengthFrom"].(string)
		ext := strings.ToLower(path.Ext(file))
		if ext != ".txt" && ext != ".text" {
			return Descriptor{}, errors.New("expected an S3 lengthFrom text fixture")
		}
		data, err := read(root, file)
		if err != nil || !utf8.Valid(data) {
			return Descriptor{}, errors.New("expected a local S3 UTF-8 length fixture within 64 KiB")
		}
		text := string(data)
		d.LengthFrom = &text
	}
	if structuredBody {
		d.JSON, _ = obj["json"].(string)
		if !structured(d.JSON) {
			return Descriptor{}, errors.New("expected a literal S3 JSON or YAML body fixture")
		}
	} else {
		file, _ := obj["bytes"].(string)
		d.Bytes, err = read(root, file)
		if err != nil {
			return Descriptor{}, err
		}
	}
	if err := d.integrity(obj); err != nil {
		return Descriptor{}, err
	}
	if _, err := d.Resolve(nil, maxBody); err != nil {
		return Descriptor{}, err
	}
	return d, nil
}

// The four required fields have already been validated. An optional fifth
// field can supply a digest or reuse one unambiguous local source.
func (d *Descriptor) integrity(obj map[string]any) error {
	if len(obj) == 4 {
		return nil
	}
	if len(obj) != 5 {
		return errors.New("expected at most one S3 sha256 or sha256From field")
	}
	if value, ok := obj["sha256"]; ok {
		s, _ := value.(string)
		var digest [sha256.Size]byte
		invalid := errors.New("expected an S3 SHA-256 digest of 64 lowercase hexadecimal digits")
		if len(s) != 2*sha256.Size || strings.ToLower(s) != s {
			return invalid
		}
		if _, err := hex.Decode(digest[:], []byte(s)); err != nil {
			return invalid
		}
		d.SHA256 = &digest
		return nil
	}
	if _, ok := obj["sha256From"]; !ok {
		return errors.New("unexpected S3 descriptor field")
	}
	file, _ := obj["sha256From"].(string)
	fromText, fromBytes := file == obj["lengthFrom"], file == obj["bytes"]
	if file == "" || fromText == fromBytes {
		return errors.New("expected S3 sha256From to name exactly one lengthFrom or bytes fixture")
	}
	if fromBytes {
		d.SHA256 = new(sha256.Sum256(d.Bytes))
	} else {
		d.hashLengthSource = true
	}
	return nil
}

func read(root, name string) ([]byte, error) {
	invalid := errors.New("expected a local S3 fixture within 64 KiB")
	if name == "" || strings.Contains(name, "${") {
		return nil, invalid
	}
	f, err := fixture.Open(root, name)
	if err != nil {
		return nil, invalid
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBody+1))
	closeErr := f.Close()
	if err != nil || closeErr != nil || len(data) > maxBody {
		return nil, invalid
	}
	return data, nil
}

// Resolve expands only top-level string slots. A nil lookup checks static
// constraints offline without resolving any scenario variables.
func (d Descriptor) Resolve(get func(string) (any, bool), limit int) (Descriptor, error) {
	remaining := maxMetadata
	meta := make(map[string]string, len(d.Metadata))
	for key, v := range d.Metadata {
		remaining -= len(key)
		value, _, err := render(v, get, remaining)
		if err != nil || strings.ContainsAny(value, "\r\n\x00") {
			return Descriptor{}, errors.New("invalid S3 metadata template or value")
		}
		meta[key] = value
		remaining -= len(value)
	}
	d.Metadata = meta
	pending := false
	if d.LengthFrom != nil {
		body, dynamic, err := render(*d.LengthFrom, get, limit)
		if err != nil {
			return Descriptor{}, errors.New("invalid S3 length template or value")
		}
		d.Length = len(body)
		pending = dynamic && get == nil
		if d.hashLengthSource && !pending {
			d.SHA256 = new(sha256.Sum256([]byte(body)))
		}
	}
	if d.Length > limit || d.JSON == "" && !pending && len(d.Bytes) != d.Length {
		return Descriptor{}, errors.New("inconsistent S3 fixture length or byte limit")
	}
	return d, nil
}

// Bound substitutions before the shared template renderer appends them.
func render(text string, get func(string) (any, bool), limit int) (string, bool, error) {
	invalid := errors.New("invalid S3 template")
	budget := limit
	dynamic := false
	result, err := fixture.String(text, func(name string) (any, error) {
		if !variable.MatchString(name) {
			return nil, invalid
		}
		dynamic = true
		if get == nil {
			return "", nil
		}
		raw, _ := get(name)
		s, ok := raw.(string)
		if !ok || len(s) > budget || !utf8.ValidString(s) {
			return nil, invalid
		}
		budget -= len(s)
		return s, nil
	})
	if err != nil || len(result) > limit {
		return "", false, invalid
	}
	return result, dynamic, nil
}
