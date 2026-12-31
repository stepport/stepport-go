package s3match

import (
	"errors"
	"strings"

	"github.com/stepport/stepport-go/internal/selector"
)

// CapturePath restricts the shared JSONPath grammar to a child of the
// verified JSON body or a single, canonical user metadata name. Neither
// the whole envelope nor a wildcard over the envelope is a field.
func CapturePath(path string) (source, field string, err error) {
	invalid := errors.New("expected an S3 JSON body field or selected metadata name")
	if _, err := selector.JSONPath(nil, path); err != nil {
		return "", "", invalid
	}
	source, rest, wildcard, ok := selector.ObjectChild(path[1:])
	if !ok || wildcard || rest == "" {
		return "", "", invalid
	}
	switch source {
	case "body":
		return source, "", nil
	case "metadata":
		name, tail, wildcard, ok := selector.ObjectChild(rest)
		if ok && !wildcard && tail == "" && token.MatchString(name) &&
			name == strings.ToLower(name) && !strings.HasPrefix(name, "x-amz-meta-") {
			return source, name, nil
		}
	}
	return "", "", invalid
}
