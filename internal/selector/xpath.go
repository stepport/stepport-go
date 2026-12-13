package selector

import (
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stepport/stepport-go/internal/fixture"
)

const (
	xmlNamespace = "http://www.w3.org/XML/1998/namespace"
	xpathName    = `[\p{L}_][\p{L}\p{Nd}\p{M}_.-]*`
)

var xpathPrefix = regexp.MustCompile("^" + xpathName + "$")
var xpathStep = regexp.MustCompile(`^(?:(` + xpathName + `):)?(` + xpathName + `|\*)(?:\[([1-9][0-9]*)\])?$`)

type xpathQuery struct {
	elements  []elementTest
	attribute xml.Name
	text      bool
}

type elementTest struct {
	name     xml.Name
	position int
	seen     int
}

func (test *elementTest) matches(name xml.Name) bool {
	if test.name.Local != "*" && test.name != name {
		return false
	}
	test.seen++
	return test.position == 0 || test.seen == test.position
}

// XPath returns string-values in document order for absolute child paths.
// A final @name or text() selects attributes or immediate text nodes.
func XPath(document, path string, namespaces map[string]string) ([]any, error) {
	q, err := parseXPath(path, namespaces)
	if err != nil {
		return nil, err
	}
	// Token resolves namespaces but accepts undeclared prefixes on its own.
	if err := fixture.ValidateXML(document); err != nil {
		return nil, err
	}
	d := xml.NewDecoder(strings.NewReader(document))
	matches := []any{}
	var value strings.Builder
	depth := 0
	for {
		token, err := d.Token()
		if err == io.EOF {
			return matches, nil
		}
		if err != nil {
			return nil, errors.New("malformed XML")
		}
		if data, ok := token.(xml.CharData); ok {
			// Element values include descendant text. Adjacent text and CDATA
			// form one text node, separated by elements, comments or instructions.
			if q.attribute.Local == "" && (depth == len(q.elements) || depth > len(q.elements) && !q.text) {
				value.Write(data)
			}
			continue
		}
		if q.text && value.Len() > 0 {
			matches = append(matches, value.String())
			value.Reset()
		}
		switch t := token.(type) {
		case xml.StartElement:
			if depth < len(q.elements) && !q.elements[depth].matches(t.Name) {
				if err := d.Skip(); err != nil {
					return nil, errors.New("malformed XML")
				}
				continue
			}
			depth++
			if depth < len(q.elements) {
				q.elements[depth].seen = 0
			} else if depth == len(q.elements) && q.attribute.Local != "" {
				for _, attr := range t.Attr {
					if attr.Name == q.attribute {
						matches = append(matches, attr.Value)
					}
				}
			}
		case xml.EndElement:
			if depth == len(q.elements) && !q.text && q.attribute.Local == "" {
				matches = append(matches, value.String())
				value.Reset()
			}
			depth--
		}
	}
}

func parseXPath(path string, namespaces map[string]string) (xpathQuery, error) {
	var q xpathQuery
	for prefix, uri := range namespaces {
		if !xpathPrefix.MatchString(prefix) || prefix == "xmlns" || uri == "" || !utf8.ValidString(uri) ||
			(prefix == "xml") != (uri == xmlNamespace) || strings.ContainsFunc(uri, unicode.IsSpace) ||
			uri == "xmlns" || uri == "http://www.w3.org/2000/xmlns/" {
			return q, errors.New("invalid XPath namespace binding")
		}
	}
	if len(path) > 4096 || !strings.HasPrefix(path, "/") {
		return q, errors.New("expected an absolute XPath of at most 4096 bytes")
	}
	invalid := errors.New("unsupported XPath syntax")
	parts := strings.Split(path[1:], "/")
	for i, part := range parts {
		terminal := i > 0 && i == len(parts)-1
		if terminal && part == "text()" {
			q.text = true
			return q, nil
		}
		part, attr := strings.CutPrefix(part, "@")
		m := xpathStep.FindStringSubmatch(part)
		if m == nil || (m[1] != "" && m[2] == "*") {
			return q, invalid
		}
		name := xml.Name{Local: m[2]}
		if prefix := m[1]; prefix != "" {
			name.Space = namespaces[prefix]
			if prefix == "xml" {
				name.Space = xmlNamespace
			}
			if name.Space == "" {
				return q, errors.New("unbound XPath namespace prefix")
			}
		}
		if attr {
			if !terminal || name.Local == "*" || m[3] != "" || name == (xml.Name{Local: "xmlns"}) {
				return q, invalid
			}
			q.attribute = name
			return q, nil
		}
		test := elementTest{name: name}
		if m[3] != "" {
			pos, err := strconv.ParseUint(m[3], 10, 31)
			if err != nil {
				return q, invalid
			}
			test.position = int(pos)
		}
		if len(q.elements) == 128 {
			return q, errors.New("XPath exceeds 128 element steps")
		}
		q.elements = append(q.elements, test)
	}
	return q, nil
}
