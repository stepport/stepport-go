package postgresql

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stepport/stepport-go/internal/fixture"
)

// Additional result column types. Bindings retain the original type set.
const (
	Boolean     Type = "boolean"
	Numeric     Type = "numeric"
	Date        Type = "date"
	TimestampTZ Type = "timestamptz"
	JSON        Type = "json"
	JSONB       Type = "jsonb"
)

func (kind Type) resultOID() uint32 {
	switch kind {
	case Boolean:
		return pgtype.BoolOID
	case Numeric:
		return pgtype.NumericOID
	case Date:
		return pgtype.DateOID
	case TimestampTZ:
		return pgtype.TimestamptzOID
	case JSON:
		return pgtype.JSONOID
	case JSONB:
		return pgtype.JSONBOID
	}
	return kind.oid()
}

// A cell key is comparable only within its declared column. Reserve the
// empty key for SQL NULL, so even empty text needs a nonempty key.
func (kind Type) expectedCell(value any, nullable bool) (string, bool) {
	if value == nil {
		return "", nullable && kind.resultOID() != 0
	}
	switch kind {
	case UUID, BigInt, Text:
		native, ok := kind.value(value)
		if !ok {
			return "", false
		}
		switch v := native.(type) {
		case [16]byte:
			return uuid.UUID(v).String(), true
		case int64:
			return strconv.FormatInt(v, 10), true
		case string:
			return "=" + v, true
		}
	case Boolean:
		b, ok := value.(bool)
		return strconv.FormatBool(b), ok
	case Numeric:
		if s, ok := value.(string); ok {
			value = json.Number(s)
		}
		return decimalKey(value)
	case Date:
		s, _ := value.(string)
		d, err := time.Parse(time.DateOnly, s)
		return s, err == nil && d.Year() > 0
	case TimestampTZ:
		s, _ := value.(string)
		return instantKey(s)
	case JSON, JSONB:
		wrapper, _ := value.(map[string]any)
		if v, ok := wrapper["json"]; ok && len(wrapper) == 1 {
			return jsonKey(v)
		}
	}
	return "", false
}

// Decode once to both a comparison key and a value owned by the snapshot.
// Never retain pgx's row buffers or replace a precise wire number with its
// normalized comparison key. A wrapped JSON null remains distinct from SQL NULL.
func (kind Type) actualCell(raw []byte, nullable bool) (string, any, bool) {
	if raw == nil {
		return "", nil, nullable && kind.resultOID() != 0
	}
	var value any
	switch kind {
	case BigInt, Numeric:
		value = json.Number(raw)
	case Boolean:
		if string(raw) != "t" && string(raw) != "f" {
			return "", nil, false
		}
		value = string(raw) == "t"
	case TimestampTZ:
		// The reader requests ISO dates and UTC, e.g. 2026-01-02 03:04:05.6+00.
		s, ok := strings.CutSuffix(string(raw), "+00")
		if !ok || len(s) < 19 || s[10] != ' ' {
			return "", nil, false
		}
		value = s[:10] + "T" + s[11:] + "Z"
	case JSON, JSONB:
		v, err := fixture.Decode(raw)
		if err != nil {
			return "", nil, false
		}
		value = map[string]any{"json": v}
	default:
		value = string(raw)
	}
	key, ok := kind.expectedCell(value, false)
	switch kind {
	case BigInt:
		ok = ok && key == string(raw)
	case UUID, TimestampTZ:
		value = key
	}
	return key, value, ok
}

// time.Parse alone accepts a comma, a one-digit hour, sub-microsecond
// precision and offsets such as +24:00.
var instantPattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,6})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

func instantKey(s string) (string, bool) {
	if !instantPattern.MatchString(s) {
		return "", false
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil || t.Year() == 0 || t.UTC().Year() < 1 || t.UTC().Year() > 9999 {
		return "", false
	}
	return t.UTC().Format(time.RFC3339Nano), true
}

// Keep the core's decimal bounds. Store the significant digits and adjusted
// exponent separately so many small tokens like 1e4096 stay small.
func decimalKey(value any) (string, bool) {
	switch n := value.(type) {
	case json.Number:
		if n == "" || len(n) > 4096 {
			return "", false
		}
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
	default:
		return "", false
	}
	raw, err := json.Marshal(value) // Validate JSON number syntax before splitting.
	if err != nil {
		return "", false
	}
	s, exponent := string(raw), 0
	if i := strings.IndexAny(s, "Ee"); i >= 0 {
		exponent, err = strconv.Atoi(s[i+1:])
		if err != nil || exponent < -4096 || exponent > 4096 {
			return "", false
		}
		s = s[:i]
	}
	s, negative := strings.CutPrefix(s, "-")
	whole, fraction, _ := strings.Cut(s, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return "0", true
	}
	coefficient := strings.TrimRight(digits, "0")
	exponent += len(digits) - len(coefficient) - len(fraction)
	if negative {
		coefficient = "-" + coefficient
	}
	return coefficient + "e" + strconv.Itoa(exponent), true
}

func jsonKey(value any) (string, bool) {
	v, ok := normalizeJSON(value, 0)
	if !ok {
		return "", false
	}
	raw, err := json.Marshal(v) // Sort object keys and preserve array order.
	return string(raw), err == nil
}

// Build a fresh tree so normalization never mutates the scenario's data.
// Check template values too, including invalid UTF-8 and deep containers.
func normalizeJSON(value any, depth int) (any, bool) {
	switch v := value.(type) {
	case nil, bool:
		return v, true
	case string:
		return v, utf8.ValidString(v)
	case []any:
		if depth >= 128 || v == nil {
			return nil, false
		}
		out := make([]any, len(v))
		for i, item := range v {
			child, ok := normalizeJSON(item, depth+1)
			if !ok {
				return nil, false
			}
			out[i] = child
		}
		return out, true
	case map[string]any:
		if depth >= 128 || v == nil {
			return nil, false
		}
		out := make(map[string]any, len(v))
		for name, item := range v {
			child, ok := normalizeJSON(item, depth+1)
			if !ok || !utf8.ValidString(name) {
				return nil, false
			}
			out[name] = child
		}
		return out, true
	}
	number, ok := decimalKey(value)
	return json.Number(number), ok
}
