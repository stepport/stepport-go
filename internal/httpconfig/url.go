// Package httpconfig checks addresses shared by the HTTP extensions.
package httpconfig

import (
	"net/url"
	"strings"
)

// BaseURL accepts an HTTP(S) origin with an optional path prefix.
func BaseURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") &&
		u.Hostname() != "" && u.User == nil && !strings.ContainsAny(raw, "?#")
}

// Path accepts a path relative to a configured origin, before or after expansion.
func Path(path string) bool {
	return strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//") && !strings.ContainsAny(path, "?#\r\n")
}
