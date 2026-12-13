package assertion

import (
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/stepport/stepport-go/internal/fixture"
)

// MatchXML compares a rendered fixture with a literal XML document.
func MatchXML(expected, actual string) error {
	// The fixture loader already validates the expectation. Check the entire
	// response too, including namespace bindings, directives and trailing data.
	if err := fixture.ValidateXML(actual); err != nil {
		return fmt.Errorf("invalid XML: %w", err)
	}
	var want, got xmlNode
	if xml.NewDecoder(strings.NewReader(expected)).Decode(&want) != nil ||
		xml.NewDecoder(strings.NewReader(actual)).Decode(&got) != nil {
		return errors.New("cannot decode XML for comparison")
	}
	// Reuse the same path buffer across siblings up to the XML depth limit.
	return want.compare(&got, make([]int, 0, 128))
}

// XML tokens have expanded names. Keep text and elements in document order.
// An empty name denotes a text node.
type xmlNode struct {
	name     xml.Name
	attrs    []xml.Attr
	children []xmlNode
	text     string
	preserve bool
}

func (n *xmlNode) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	n.name = start.Name
	n.attrs = start.Attr[:0]
	for _, a := range start.Attr {
		if a.Name.Space == "xmlns" || a.Name.Space == "" && a.Name.Local == "xmlns" {
			continue
		}
		n.attrs = append(n.attrs, a)
		if a.Name.Space == "http://www.w3.org/XML/1998/namespace" && a.Name.Local == "space" {
			n.preserve = a.Value == "preserve"
		}
	}
	// Validation guarantees unique expanded names. Retain the decoder's
	// attribute slice in a stable order instead of a map per element.
	slices.SortFunc(n.attrs, func(a, b xml.Attr) int {
		return cmp.Or(strings.Compare(a.Name.Space, b.Name.Space), strings.Compare(a.Name.Local, b.Name.Local))
	})
	var text strings.Builder
	var elements, mixed bool
	for {
		token, err := d.Token()
		if err != nil {
			return err
		}
		switch t := token.(type) {
		case xml.CharData:
			text.Write(t)
			continue
		case xml.StartElement, xml.EndElement:
		default:
			continue // Comments and processing instructions do not split text.
		}
		if text.Len() > 0 {
			value := text.String()
			n.children = append(n.children, xmlNode{text: value})
			mixed = mixed || strings.Trim(value, " \r\n\t") != ""
			text.Reset()
		}
		child, ok := token.(xml.StartElement)
		if !ok {
			// Only discard indentation in element-only content.
			if elements && !mixed && !n.preserve {
				n.children = slices.DeleteFunc(n.children, func(v xmlNode) bool { return v.name.Local == "" })
			}
			return nil
		}
		elements = true
		node := xmlNode{preserve: n.preserve}
		if err := d.DecodeElement(&node, &child); err != nil {
			return err
		}
		n.children = append(n.children, node)
	}
}

func (n *xmlNode) compare(got *xmlNode, path []int) error {
	mismatch := func(reason string) error {
		var location strings.Builder
		location.WriteString("/*")
		for _, pos := range path {
			fmt.Fprintf(&location, "/node()[%d]", pos)
		}
		return fmt.Errorf("XML %s: %s", location.String(), reason)
	}
	switch {
	case n.name != got.name:
		return mismatch("node name mismatch")
	case !slices.Equal(n.attrs, got.attrs):
		return mismatch("attribute mismatch")
	case n.text != got.text:
		return mismatch("text mismatch")
	case len(n.children) != len(got.children):
		return mismatch(fmt.Sprintf("expected %d children, got %d", len(n.children), len(got.children)))
	}
	for i := range n.children {
		if err := n.children[i].compare(&got.children[i], append(path, i+1)); err != nil {
			return err
		}
	}
	return nil
}
