// Package selector evaluates the supported path expressions on decoded values.
package selector

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/stepport/stepport-go/internal/fixture"
)

// JSONPath evaluates RFC 9535 child segments. A selected null contributes one
// nil value. A missing member, invalid target type or out-of-range index
// contributes no values. Object wildcards visit keys in UTF-8 order.
func JSONPath(value any, path string) ([]any, error) {
	if len(path) > 4096 || !utf8.ValidString(path) || !strings.HasPrefix(path, "$") {
		return nil, errors.New("expected a UTF-8 JSONPath starting with $ of at most 4096 bytes")
	}
	nodes := []any{value}
	remaining := 1 << 20 // Bound expansion even for shared or cyclic Go values.
	rest := path[1:]
	for depth := 0; rest != ""; depth++ {
		if depth >= 128 {
			return nil, errors.New("JSONPath exceeds 128 segments")
		}
		// Validate every segment, even after a selection with no matches.
		rest = strings.TrimLeft(rest, jsonSpace)
		step, tail, ok := childSegment(rest)
		if !ok {
			return nil, fmt.Errorf("invalid or unsupported JSONPath segment at byte %d", len(path)-len(rest)+1)
		}
		rest = tail
		next := []any{}
		for _, node := range nodes {
			next, ok = step.appendChildren(next, node, remaining)
			if !ok {
				return nil, errors.New("JSONPath selection limit exceeded")
			}
		}
		remaining -= len(next)
		nodes = next
	}
	return nodes, nil
}

const jsonSpace = " \t\r\n"

// RFC 9535 permits any non-ASCII scalar as a shorthand name character.
var memberName = regexp.MustCompile(`^[A-Za-z_\x{80}-\x{10FFFF}][A-Za-z_0-9\x{80}-\x{10FFFF}]*`)

type jsonStep struct {
	name              string
	index             int64
	byIndex, wildcard bool
}

func (s jsonStep) appendChildren(dst []any, node any, limit int) ([]any, bool) {
	switch v := node.(type) {
	case map[string]any:
		if s.wildcard {
			if len(v) > limit-len(dst) {
				return nil, false
			}
			for _, key := range slices.Sorted(maps.Keys(v)) {
				dst = append(dst, v[key])
			}
		} else if item, found := v[s.name]; found && !s.byIndex {
			dst = append(dst, item)
		}
	case []any:
		if s.wildcard {
			if len(v) > limit-len(dst) {
				return nil, false
			}
			dst = append(dst, v...)
		} else if s.byIndex {
			i := s.index
			if i < 0 {
				i += int64(len(v))
			}
			if i >= 0 && i < int64(len(v)) {
				dst = append(dst, v[i])
			}
		}
	}
	return dst, len(dst) <= limit
}

// ObjectChild reads the next segment after the root or a previously parsed
// child in a validated JSONPath. An array index cannot select an object member.
func ObjectChild(rest string) (name, tail string, wildcard, ok bool) {
	step, tail, ok := childSegment(strings.TrimLeft(rest, jsonSpace))
	return step.name, tail, step.wildcard, ok && !step.byIndex
}

func childSegment(s string) (jsonStep, string, bool) {
	var step jsonStep
	if tail, ok := strings.CutPrefix(s, "."); ok {
		if rest, wildcard := strings.CutPrefix(tail, "*"); wildcard {
			return jsonStep{wildcard: true}, rest, true
		}
		step.name = memberName.FindString(tail)
		return step, tail[len(step.name):], step.name != ""
	}
	tail, ok := strings.CutPrefix(s, "[")
	tail = strings.TrimLeft(tail, jsonSpace)
	if !ok || tail == "" {
		return step, "", false
	}
	switch tail[0] {
	case '*':
		step.wildcard = true
		tail = tail[1:]
	case '"', '\'':
		step.name, tail, ok = quotedMember(tail)
		if !ok {
			return step, "", false
		}
	default:
		end := strings.IndexByte(tail, ']')
		if end < 0 {
			return step, "", false
		}
		literal := strings.TrimRight(tail[:end], jsonSpace)
		i, err := strconv.ParseInt(literal, 10, 64)
		const maxIndex = 1<<53 - 1
		if err != nil || i < -maxIndex || i > maxIndex || strconv.FormatInt(i, 10) != literal {
			return step, "", false
		}
		step.byIndex, step.index = true, i
		tail = tail[end:]
	}
	tail, ok = strings.CutPrefix(strings.TrimLeft(tail, jsonSpace), "]")
	return step, tail, ok
}

// Convert the quote delimiter and its escapes, then let the strict JSON
// decoder check control characters, Unicode surrogate pairs and other escapes.
func quotedMember(s string) (name, rest string, ok bool) {
	quote := s[0]
	buf := []byte{'"'}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == quote {
			v, err := fixture.Decode(append(buf, '"'))
			if err != nil {
				return "", "", false
			}
			return v.(string), s[i+1:], true
		}
		switch c {
		case '\\':
			i++
			if i == len(s) {
				return "", "", false
			}
			c = s[i]
			if c != quote && (c == '\'' || c == '"') {
				return "", "", false
			}
			if c != '\'' {
				buf = append(buf, '\\')
			}
		case '"':
			buf = append(buf, '\\')
		}
		buf = append(buf, c)
	}
	return "", "", false
}
