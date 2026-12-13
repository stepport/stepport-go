package httpconfig

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
)

// EncodeBody encodes a rendered fixture for sending or serving over HTTP.
func EncodeBody(format string, value any) ([]byte, string, error) {
	switch format {
	case "json", "yaml":
		// YAML is an alternative source for a structured JSON body.
		data, err := json.Marshal(value)
		if err != nil {
			return nil, "", errors.New("cannot encode JSON body")
		}
		return data, "application/json", nil
	case "xml":
		return []byte(value.(string)), "application/xml", nil
	case "text":
		return []byte(value.(string)), "text/plain; charset=utf-8", nil
	default:
		return nil, "", errors.New("unsupported HTTP body format")
	}
}

// RFC 9110 field names are tokens. Values may contain tabs, but no other controls.
var (
	headerName    = regexp.MustCompile(`^[!#$%&'*+\-.^_\x60|~0-9A-Za-z]+$`)
	headerControl = regexp.MustCompile(`[\x00-\x08\x0a-\x1f\x7f]`)
)

// Token reports whether name is a valid HTTP token.
func Token(name string) bool { return headerName.MatchString(name) }

// HeaderName excludes fields managed by the HTTP transport.
func HeaderName(name string) bool {
	switch http.CanonicalHeaderKey(name) {
	case "Host", "Content-Length", "Transfer-Encoding", "Trailer":
		// These are written by the transport.
		return false
	}
	return Token(name)
}

// HeaderValue rejects controls and surrounding whitespace.
func HeaderValue(value string) bool {
	// Leading or trailing space and tab bytes are stripped by net/http.
	return !headerControl.MatchString(value) && strings.Trim(value, " \t") == value
}
