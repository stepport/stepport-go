package main

import (
	"encoding/json"
	"errors"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/fixture"
)

// Only the registered suite knows the concrete record or query behind a
// name. Never infer a schema from the names in the payment examples.
var storageName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)
var storageIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var resultSelector = regexp.MustCompile(`^\$\s*(?:\.\*|\[\s*(?:\*|(-?[0-9]+))\s*\])\s*(\[\s*-?[0-9])?`)

const maxResultRows = 1000

// The syntax has already been checked by JSONPath. Even the largest
// registration can only return an array of up to 1000 row objects.
func possibleResultPath(path string) bool {
	if path == "$" {
		return true
	}
	match := resultSelector.FindStringSubmatch(path)
	if match == nil || match[2] != "" {
		return false
	}
	if match[1] == "" {
		return true
	}
	index, err := strconv.Atoi(match[1])
	return err == nil && index >= -maxResultRows && index < maxResultRows
}

func (c *strictChecker) storage(id string, values []string) strictIssue {
	issue := checkStorage(id, values, c.root, c.assertions.Fixtures)
	if issue.deferred && strings.HasSuffix(id, ".capture") {
		// A later HTTP template can refer to this key. Its value remains unknown.
		c.keys[values[len(values)-1]] = true
	}
	return issue
}

// The selected portable grammar has already verified the argument count.
func checkStorage(id string, v []string, fixtures string, options map[string]stepport.MatchOptions) strictIssue {
	if !storageName.MatchString(v[0]) {
		return strictIssue{message: "expected a registered storage name with 1 to 63 identifier characters"}
	}
	if strings.HasPrefix(id, "redis.") {
		if id == "redis.record" {
			// The original replay step takes two scenario keys directly.
			if !storageKey(v[1]) || !storageKey(v[2]) {
				return strictIssue{message: "expected top-level Redis key and payment ID variables"}
			}
		} else if !storageName.MatchString(v[1]) {
			return strictIssue{message: "expected a registered Redis binding name"}
		}
	}
	switch id {
	case "redis.capture", "postgresql.capture":
		// JSONPath parses every segment even when the input has no matches.
		selector := v[len(v)-2]
		if _, err := stepport.JSONPath(nil, selector); err != nil {
			return strictIssue{message: "expected a valid storage JSONPath selector"}
		}
		if id == "postgresql.capture" && !possibleResultPath(selector) {
			return strictIssue{message: "select a row in the PostgreSQL result array (up to 1000 rows) before selecting a column"}
		}
		if !storageKey(v[len(v)-1]) {
			return strictIssue{message: "expected a top-level scenario key for capture"}
		}
		return strictIssue{deferred: true, message: "run the registered Go suite to verify the selected snapshot and field"}
	case "redis.waitAbsent", "redis.waitPresent", "redis.waitMatch", "postgresql.wait":
		dynamic, err := storageTemplate(v[len(v)-1])
		if err != nil {
			return strictIssue{message: "invalid storage wait duration placeholder"}
		}
		if !dynamic {
			if d, err := time.ParseDuration(v[len(v)-1]); err != nil || d <= 0 {
				return strictIssue{message: "expected a positive storage wait duration"}
			}
		}
	}
	switch id {
	case "redis.match", "redis.waitMatch":
		if msg := storageFixture(fixtures, v[2], id, options[path.Clean(v[2])].Literal); msg != "" {
			return strictIssue{message: msg}
		}
	case "postgresql.row", "postgresql.rows", "postgresql.wait":
		if msg := storageFixture(fixtures, v[1], id, false); msg != "" {
			return strictIssue{message: msg}
		}
		return strictIssue{deferred: true, message: "run the registered Go suite to verify PostgreSQL bindings, column types and returned rows"}
	case "redis.record", "redis.absent", "redis.present", "redis.waitAbsent", "redis.waitPresent":
	default:
		return strictIssue{message: "unknown storage step"}
	}
	return strictIssue{deferred: true, message: "run the registered Go suite to verify Redis record bindings, content and expiry"}
}

func storageKey(key string) bool {
	return key != "" && key == strings.TrimSpace(key) && !strings.ContainsAny(key, ".[]")
}

// Use the runtime tokenizer without looking up environment variables,
// evaluating functions or inventing values for generated bindings.
func storageTemplate(text string) (bool, error) {
	dynamic := false
	_, err := fixture.String(text, func(ref string) (any, error) {
		dynamic = true
		return storageReference(ref)
	})
	return dynamic, err
}

func storageReference(ref string) (any, error) {
	invalid := errors.New("invalid storage placeholder")
	if name, ok := strings.CutPrefix(ref, "env."); ok {
		if !storageIdentifier.MatchString(name) {
			return nil, invalid
		}
	} else if name, ok := strings.CutSuffix(ref, "()"); ok {
		if !storageIdentifier.MatchString(name) {
			return nil, invalid
		}
	} else {
		if strings.ContainsAny(ref, "${}()\r\n") {
			return nil, invalid
		}
		for field := range strings.SplitSeq(ref, ".") {
			key, rest, indexed := strings.Cut(field, "[")
			if !storageKey(key) {
				return nil, invalid
			}
			if indexed {
				for part := range strings.SplitSeq(rest, "[") {
					digits, closed := strings.CutSuffix(part, "]")
					if _, err := strconv.ParseUint(digits, 10, 64); err != nil || !closed {
						return nil, invalid
					}
				}
			}
		}
	}
	return "", nil
}

// Only a whole scenario reference or a custom function can produce an
// arbitrary type. Interpolation, environment and built-in functions are text.
func storageUnknownType(value any) bool {
	s, ok := value.(string)
	return ok && strings.HasPrefix(s, "${") && strings.IndexByte(s, '}') == len(s)-1 &&
		!strings.HasPrefix(s, "${env.") && s != "${now()}" && s != "${uuid()}"
}

func storageFixture(root, name, id string, literal bool) string {
	postgres := strings.HasPrefix(id, "postgresql.")
	var err error
	var doc any
	switch strings.ToLower(path.Ext(name)) {
	case ".txt", ".text":
		if postgres {
			return "expected a PostgreSQL JSON or YAML fixture"
		}
		_, _, err = fixture.Load(root, name, storageReference)
	case ".json", ".yaml", ".yml":
		doc, err = fixture.Structured(root, name)
	default:
		return "expected a supported storage fixture extension"
	}
	if err != nil {
		if diagnostic.From(err).Category == diagnostic.Reference {
			return badFixture
		}
		return "expected a valid storage fixture of at most 1 MiB"
	}
	if !optionalDocument(doc, true) {
		return "invalid storage fixture placeholder or numeric range"
	}
	if !postgres && !literal && !fixtureMatchers(doc, false) {
		return "invalid Redis fixture matcher"
	}
	if postgres && !storageUnknownType(doc) {
		return checkPostgreSQLFixture(doc, id == "postgresql.row")
	}
	return ""
}

// Check strings even below unknown keys. The assertion numeric limits
// apply to comparisons but not to a JSON body sent as a command.
func optionalDocument(value any, comparing bool) bool {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if !optionalDocument(key, comparing) || !optionalDocument(item, comparing) {
				return false
			}
		}
	case []any:
		for _, item := range v {
			if !optionalDocument(item, comparing) {
				return false
			}
		}
	case string:
		_, err := storageTemplate(v)
		return err == nil
	case json.Number:
		return !comparing || storageDecimal(v.String())
	}
	return true
}

// Both core assertions and PostgreSQL limit numeric tokens and exponents.
func storageDecimal(s string) bool {
	if s == "" || len(s) > 4096 {
		return false
	}
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		exp, err := strconv.Atoi(s[i+1:])
		return err == nil && exp >= -4096 && exp <= 4096
	}
	return true
}

func checkPostgreSQLFixture(value any, one bool) string {
	doc, ok := value.(map[string]any)
	if !ok || one && len(doc) != 2 || !one && len(doc) != 3 {
		return "expected PostgreSQL bindings and expected fields, plus order for complete results"
	}
	for key := range doc {
		dynamic, _ := storageTemplate(key)
		if !dynamic && key != "bindings" && key != "expected" && (one || key != "order") {
			return "unexpected PostgreSQL fixture field"
		}
	}
	if v, known := doc["bindings"]; known && !storageUnknownType(v) {
		const msg = "expected PostgreSQL bindings to be an array of strings or signed 64-bit integers"
		bindings, ok := v.([]any)
		if !ok {
			return msg
		}
		for _, binding := range bindings {
			if !postgresScalar(binding) {
				return msg
			}
		}
	}
	if v, known := doc["order"]; known {
		order, ok := v.(string)
		dynamic, _ := storageTemplate(order)
		if !ok || !dynamic && order != "ordered" && order != "unordered" {
			return "expected PostgreSQL order to be ordered or unordered"
		}
	}
	expected, known := doc["expected"]
	if !known || storageUnknownType(expected) {
		return ""
	}
	if one {
		return postgresRows([]any{expected}, true)
	}
	rows, ok := expected.([]any)
	if !ok || len(rows) > maxResultRows {
		return "expected a PostgreSQL array of at most 1000 rows"
	}
	return postgresRows(rows, false)
}

func postgresScalar(value any) bool {
	switch v := value.(type) {
	case string:
		return !strings.ContainsRune(v, 0)
	case json.Number:
		_, err := v.Int64()
		return err == nil
	}
	return false
}

func postgresRows(rows []any, one bool) string {
	width := 0
	columns := make(map[string]cellKinds)
	for _, item := range rows {
		if storageUnknownType(item) {
			continue
		}
		row, ok := item.(map[string]any)
		if !ok || len(row) == 0 || !one && len(row) > 64 {
			return "expected nonempty PostgreSQL row objects with at most 64 columns for complete results"
		}
		if width != 0 && len(row) != width {
			return "expected the same PostgreSQL columns in every row"
		}
		width = len(row)
		for _, name := range slices.Sorted(maps.Keys(row)) {
			cell := row[name]
			if one && !postgresScalar(cell) {
				return "expected a string or signed 64-bit integer in a single PostgreSQL row"
			}
			kinds := postgresCell(cell)
			if kinds == 0 {
				return "expected a PostgreSQL scalar, null or a single json wrapper"
			}
			if dynamic, _ := storageTemplate(name); !dynamic {
				if !storageName.MatchString(name) {
					return "invalid PostgreSQL column name"
				}
				if previous, seen := columns[name]; seen {
					kinds &= previous
					if kinds == 0 {
						return "incompatible PostgreSQL values for the same column"
					}
				}
				columns[name] = kinds
			}
		}
		if len(columns) > width {
			return "expected the same PostgreSQL columns in every row"
		}
	}
	return ""
}

// Intersect possible types across rows. A quoted decimal can be text or
// numeric. A null or an unknown whole value cannot narrow the column.
type cellKinds uint8

const (
	cellText cellKinds = 1 << iota
	cellNumber
	cellBoolean
	cellJSON
	anyCell = cellText | cellNumber | cellBoolean | cellJSON
)

func postgresCell(value any) cellKinds {
	switch v := value.(type) {
	case nil:
		return anyCell
	case bool:
		return cellBoolean
	case json.Number:
		return cellNumber
	case string:
		if storageUnknownType(v) {
			return anyCell
		}
		if strings.ContainsRune(v, 0) {
			return 0
		}
		if dynamic, _ := storageTemplate(v); dynamic {
			return cellText | cellNumber
		}
		if storageDecimal(v) {
			if _, err := json.Marshal(json.Number(v)); err == nil {
				return cellText | cellNumber
			}
		}
		return cellText
	case map[string]any:
		for name := range v {
			dynamic, _ := storageTemplate(name)
			if len(v) == 1 && (name == "json" || dynamic) {
				return cellJSON
			}
		}
	}
	return 0
}
