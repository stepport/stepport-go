package httpconfig

import (
	"errors"
	"net/url"
	"strings"

	"github.com/stepport/stepport-go/internal/fixture"
)

// RequestPath expands each dynamic segment independently. A slash in a value belongs to
// the parameter, and cannot change the number of segments on the wire.
func RequestPath(interpolate func(string) (string, error), path string) (string, error) {
	if !Path(path) {
		return "", errors.New("expected a single leading slash and no query or fragment")
	}
	// Escape only inserted data, preserving percent escapes in the
	// template. Never decode the path before recognising placeholders.
	resolved, err := fixture.String(path, func(ref string) (any, error) {
		value, err := interpolate("${" + ref + "}")
		if err != nil {
			return nil, err
		}
		if value == "" {
			return nil, errors.New("empty HTTP path parameter")
		}
		return url.PathEscape(value), nil
	})
	if err != nil {
		return "", err
	}
	for part := range strings.SplitSeq(resolved, "/") {
		v, err := url.PathUnescape(part)
		if err != nil || v == "." || v == ".." {
			return "", errors.New("invalid HTTP path segment")
		}
	}
	return resolved, nil
}
