// Package redact removes credentials from human-readable diagnostics.
package redact

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/stepport/stepport-go/internal/diagnostic"
)

const (
	mask       = "[REDACTED]"
	headerName = `(?:proxy[-_])?authorization|(?:set[-_])?cookie|(?:x[-_])?api[-_]?key`
	credential = `(?:key|[\w-]*(?:` + headerName + `|credentials?|token|pass(?:word|wd)|secret|signature|(?:access|private)[-_]?key))`
)

// Header credentials can include whitespace, delimiters and multiple cookies.
// Mask the entire value, including when rendered as a Gherkin table cell.
var (
	keyName   = regexp.MustCompile(`(?i)^` + credential + `$`)
	header    = regexp.MustCompile(`(?i)(\b(?:` + headerName + `)[ \t]*[:|][ \t]*)[^\r\n]+`)
	row       = regexp.MustCompile(`(?im)(^[ \t|]*(?:` + credential + `)[ \t]*[:|][ \t]*)[^\r\n]+`)
	bearer    = regexp.MustCompile(`(?i)(\bbearer[ \t]+)[^\s",;']+`)
	userinfo  = regexp.MustCompile(`(?i)(https?://)[^\s/?#@]+@`)
	query     = regexp.MustCompile(`(?i)([?&]` + credential + `=)[^&#\s"']+`)
	field     = regexp.MustCompile(`(?i)"` + credential + `"\s*:\s*`)
	shortWord = regexp.MustCompile(`^\w{1,3}$`)
)

// SensitiveKey also recognises compound configuration names such as dbPassword.
func SensitiveKey(key string) bool {
	return keyName.MatchString(key)
}

// Redactor is safe for concurrent use. Its zero value masks known field names.
type Redactor struct {
	literals *strings.Replacer
	short    []*regexp.Regexp
}

// New also masks supplied values in unstructured text and common encodings.
func New(secrets []string) *Redactor {
	r := &Redactor{}
	var values []string
	for _, s := range secrets {
		if s == "" {
			continue
		}
		encoded, _ := json.Marshal(s)
		quoted := strconv.Quote(s)
		values = append(values, s, url.QueryEscape(s), url.PathEscape(s),
			string(encoded[1:len(encoded)-1]), quoted[1:len(quoted)-1])
	}
	// Prefer a complete credential over a prefix shared by two credentials.
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	seen := make(map[string]bool)
	var pairs []string
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		// A short override such as "1" should not corrupt a status like 401.
		if shortWord.MatchString(value) {
			r.short = append(r.short, regexp.MustCompile(`\b`+value+`\b`))
			continue
		}
		pairs = append(pairs, value, mask)
	}
	r.literals = strings.NewReplacer(pairs...)
	return r
}

// Decode only the affected JSON values. A credential can itself be an
// array or object, and the surrounding diagnostic need not be JSON.
func maskFields(s string) string {
	var out strings.Builder
	for {
		key := field.FindStringIndex(s)
		if key == nil {
			return out.String() + s
		}
		out.WriteString(s[:key[1]])
		out.WriteString(`"` + mask + `"`)
		s = s[key[1]:]
		decoder := json.NewDecoder(strings.NewReader(s))
		if err := decoder.Decode(new(json.RawMessage)); err != nil {
			return out.String()
		}
		s = s[decoder.InputOffset():]
	}
}

func (r *Redactor) Text(s string) string {
	s = maskFields(s)
	s = row.ReplaceAllString(s, `${1}`+mask)
	s = header.ReplaceAllString(s, `${1}`+mask)
	s = bearer.ReplaceAllString(s, `${1}`+mask)
	s = userinfo.ReplaceAllString(s, `${1}`+mask+"@")
	s = query.ReplaceAllString(s, `${1}`+mask)
	if r != nil && r.literals != nil {
		s = r.literals.Replace(s)
		for _, re := range r.short {
			s = re.ReplaceAllString(s, mask)
		}
	}
	return s
}

// Error preserves errors.Is checks without exposing the original error to
// formatters or report generators that walk an error's Unwrap chain.
func (r *Redactor) Error(err error) error {
	if err == nil {
		return nil
	}
	return &safeError{message: r.Text(err.Error()), cause: err}
}

type safeError struct {
	message string
	cause   error
}

func (e *safeError) Error() string        { return e.message }
func (e *safeError) GoString() string     { return strconv.Quote(e.message) }
func (e *safeError) Is(target error) bool { return errors.Is(e.cause, target) }

// Preserve only the numeric evidence and fixed labels across redaction.
// The original error remains inaccessible to formatters and errors.Unwrap.
func (e *safeError) SafeDiagnostic() diagnostic.Facts { return diagnostic.From(e.cause) }
