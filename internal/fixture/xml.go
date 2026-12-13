package fixture

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const xmlURI = "http://www.w3.org/XML/1998/namespace"

// The decoder treats the XML declaration as a generic processing instruction.
var xmlDeclaration = regexp.MustCompile(`^version\s*=\s*("1\.0"|'1\.0')` +
	`(\s+encoding\s*=\s*(?i:"utf-8"|'utf-8'))?(\s+standalone\s*=\s*("(yes|no)"|'(yes|no)'))?\s*$`)

var xmlQuotedValue = regexp.MustCompile(`"[^"]*"|'[^']*'`)

// ValidateXML applies the fixture limits and strict namespace checks to a
// received document. Treat all text and attributes as literal data.
func ValidateXML(document string) error {
	if len(document) > maxSize {
		return fmt.Errorf("XML exceeds %d bytes", maxSize)
	}
	_, err := renderXML([]byte(document), func(s string) (string, error) { return s, nil })
	return err
}

// RawToken keeps lexical prefixes. The encoder checks matching tags and
// escapes interpolated values, including text that originally came from CDATA.
func renderXML(data []byte, expand func(string) (string, error)) (string, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	d := xml.NewDecoder(bytes.NewReader(data))
	var out strings.Builder
	e := xml.NewEncoder(&out)
	var scopes []map[string]string
	seenRoot := false
	for {
		line, column := d.InputPos()
		start := d.InputOffset()
		fail := func(reason string) (string, error) {
			return "", fmt.Errorf("XML at line %d, column %d: %s", line, column, reason)
		}
		token, err := d.RawToken()
		if err == io.EOF {
			if !seenRoot || e.Close() != nil {
				return fail("expected one complete root element")
			}
			return out.String(), nil
		}
		if err != nil {
			return fail("malformed XML or unsupported encoding")
		}
		switch t := token.(type) {
		case xml.StartElement:
			if len(scopes) == 0 && seenRoot {
				return fail("multiple root elements")
			}
			if len(scopes) == maxDocumentDepth {
				return fail(fmt.Sprintf("nesting exceeds %d levels", maxDocumentDepth))
			}
			// RawToken accepts adjacent attributes without the required whitespace.
			if len(t.Attr) > 1 {
				raw := data[start:d.InputOffset()]
				for _, span := range xmlQuotedValue.FindAllIndex(raw, -1) {
					if !strings.ContainsRune(" \t\n\r/>", rune(raw[span[1]])) {
						return fail("missing whitespace between attributes")
					}
				}
			}
			seenRoot = true
			scopes = append(scopes, nil)
			if err := prepareXMLElement(&t, scopes, expand); err != nil {
				return fail(err.Error())
			}
			token = t
		case xml.EndElement:
			if len(scopes) == 0 {
				return fail("unexpected end element")
			}
			scopes = scopes[:len(scopes)-1]
			token = xml.EndElement{Name: qualified(t.Name)}
		case xml.CharData:
			if len(scopes) == 0 {
				if len(bytes.Trim(data[start:d.InputOffset()], " \t\r\n")) != 0 {
					return fail("content outside the root element")
				}
				continue
			}
			value, err := expandXML(string(t), expand)
			if err != nil {
				return fail(err.Error())
			}
			token = xml.CharData(value)
		case xml.Directive:
			return fail("directives including DTDs are unsupported")
		case xml.Comment:
			if !utf8.Valid(t) || bytes.ContainsFunc(t, invalidXMLRune) {
				return fail("invalid XML comment")
			}
		case xml.ProcInst:
			sep := data[start+2+int64(len(t.Target))]
			if !validLocalName(t.Target) || !utf8.Valid(t.Inst) || bytes.ContainsFunc(t.Inst, invalidXMLRune) ||
				len(t.Inst) > 0 && !strings.ContainsRune(" \t\n\r", rune(sep)) {
				return fail("invalid processing instruction")
			}
			if strings.EqualFold(t.Target, "xml") && (t.Target != "xml" || start != 0 || !xmlDeclaration.Match(t.Inst)) {
				return fail("expected an initial XML 1.0 declaration")
			}
		}
		if err := e.EncodeToken(token); err != nil {
			return fail("mismatched XML tags")
		}
	}
}

func expandXML(value string, expand func(string) (string, error)) (string, error) {
	value, err := expand(value)
	if err != nil {
		return "", err
	}
	// EscapeText silently substitutes the replacement character for illegal input.
	if !utf8.ValidString(value) || strings.ContainsFunc(value, invalidXMLRune) {
		return "", errors.New("invalid XML character")
	}
	return value, nil
}

func invalidXMLRune(r rune) bool {
	return r < ' ' && r != '\t' && r != '\r' && r != '\n' || r == '\ufffe' || r == '\uffff'
}

// RawToken checks XML names, but a colon may legally start an XML name.
// A namespace-qualified local part has a more restrictive first character.
func validLocalName(s string) bool {
	first, _ := utf8.DecodeRuneInString(s)
	return !strings.Contains(s, ":") && (first == '_' || unicode.IsLetter(first))
}

// Apply all namespace declarations before checking names, regardless of order.
// The default namespace never qualifies an unprefixed attribute.
func prepareXMLElement(t *xml.StartElement, scopes []map[string]string, expand func(string) (string, error)) error {
	local := make(map[string]string)
	scopes[len(scopes)-1] = local
	for _, attr := range t.Attr {
		prefix, ok := declaration(attr.Name)
		if !ok {
			continue
		}
		uri := attr.Value
		if _, found := local[prefix]; found {
			return errors.New("duplicate namespace declaration")
		}
		if !validLocalName(attr.Name.Local) || prefix == "xmlns" || (prefix == "xml") != (uri == xmlURI) ||
			(prefix != "" && uri == "") || uri == "http://www.w3.org/2000/xmlns/" ||
			strings.Contains(uri, "${") || strings.ContainsFunc(uri, unicode.IsSpace) {
			return errors.New("invalid namespace binding")
		}
		local[prefix] = uri
	}
	namespace := func(n xml.Name) (string, bool) {
		if !validLocalName(n.Local) {
			return "", false
		}
		if n.Space == "" {
			return "", true
		}
		if n.Space == "xml" {
			return xmlURI, true
		}
		for i := len(scopes) - 1; i >= 0; i-- {
			if uri, ok := scopes[i][n.Space]; ok {
				return uri, true
			}
		}
		return "", false
	}
	if _, ok := namespace(t.Name); !ok {
		return errors.New("invalid element name or undeclared prefix")
	}
	t.Name = qualified(t.Name)
	seen := make(map[xml.Name]bool)
	for i, attr := range t.Attr {
		t.Attr[i].Name = qualified(attr.Name)
		if _, ok := declaration(attr.Name); ok {
			continue
		}
		uri, ok := namespace(attr.Name)
		if !ok {
			return errors.New("invalid attribute name or undeclared prefix")
		}
		name := xml.Name{Space: uri, Local: attr.Name.Local}
		if seen[name] {
			return errors.New("duplicate attribute")
		}
		seen[name] = true
		value, err := expandXML(attr.Value, expand)
		if err != nil {
			return err
		}
		t.Attr[i].Value = value
	}
	return nil
}

func declaration(name xml.Name) (string, bool) {
	if name.Space == "xmlns" {
		return name.Local, true
	}
	return "", name.Space == "" && name.Local == "xmlns"
}

func qualified(name xml.Name) xml.Name {
	if name.Space == "" {
		return name
	}
	return xml.Name{Local: name.Space + ":" + name.Local}
}
