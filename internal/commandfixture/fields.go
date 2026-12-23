// Package commandfixture checks AMQP command data without linking a broker driver.
package commandfixture

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Keep the encoded table small enough to leave room for the properties.
const (
	MaxHeaders     = 16
	MaxHeaderBytes = 2 << 10
)

// ShortString checks the required AMQP short string properties.
func ShortString(v string) bool {
	return strings.TrimSpace(v) != "" && len(v) <= 255 && utf8.ValidString(v) && !strings.ContainsAny(v, "\x00\r\n")
}

var headerName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,62}$`)

// HeaderName excludes broker-reserved headers.
func HeaderName(name string) bool {
	return headerName.MatchString(name) && !strings.HasPrefix(strings.ToLower(name), "x-")
}

// Header converts a typed application header to its exact wire type.
func Header(kind, v any) (any, bool) {
	switch kind {
	case "bool":
		b, ok := v.(bool)
		return b, ok
	case "void":
		return nil, v == nil
	case "longstr":
		s, ok := v.(string)
		return s, ok && utf8.ValidString(s)
	}
	// Template values can supply native integers as well as json.Number.
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	switch kind {
	case "int8":
		i, err := strconv.ParseInt(string(raw), 10, 8)
		return int8(i), err == nil
	case "int16":
		i, err := strconv.ParseInt(string(raw), 10, 16)
		return int16(i), err == nil
	case "int32":
		i, err := strconv.ParseInt(string(raw), 10, 32)
		return int32(i), err == nil
	case "int64":
		i, err := strconv.ParseInt(string(raw), 10, 64)
		return i, err == nil
	}
	return nil, false
}
