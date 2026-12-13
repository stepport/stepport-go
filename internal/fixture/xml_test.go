package fixture

import (
	"encoding/xml"
	"errors"
	"strings"
	"testing"
)

func TestXMLValues(t *testing.T) {
	const doc = `<?xml version="1.0" encoding="UTF-8"?>
<!-- ${literal} --><?hint ${literal}?>
<p:bill xmlns="urn:bill" p:id='${input}' xmlns:p="urn:p" id="plain" xml:lang="en">
  <memo>A &amp; ${input}</memo>
  <p:value xmlns:p="urn:other"><![CDATA[${input}]]></p:value>
  <p:tail/>
</p:bill>`
	const input = `x'" & <fake/> ]]>`
	result, err := renderXML([]byte("\ufeff"+doc), func(s string) (string, error) {
		if strings.Contains(s, "${literal}") {
			t.Error("expanded a comment or instruction")
		}
		return strings.ReplaceAll(s, "${input}", input), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`<p:bill`, `xmlns="urn:bill"`, `xmlns:p="urn:p"`, `<!-- ${literal} -->`, `<?hint ${literal}?>`} {
		if !strings.Contains(result, part) {
			t.Errorf("missing %q in %q", part, result)
		}
	}
	var bill struct {
		XMLName xml.Name  `xml:"urn:p bill"`
		ID      string    `xml:"urn:p id,attr"`
		Memo    string    `xml:"urn:bill memo"`
		Value   string    `xml:"urn:other value"`
		Tail    *struct{} `xml:"urn:p tail"`
	}
	if err := xml.Unmarshal([]byte(result), &bill); err != nil {
		t.Fatal(err)
	}
	if bill.ID != input || bill.Memo != "A & "+input || bill.Value != input || bill.Tail == nil || strings.Contains(result, "<fake/>") {
		t.Errorf("invalid expansion: %s", result)
	}
}

func TestXMLInvalid(t *testing.T) {
	for _, tc := range []struct{ doc, reason string }{
		{"", "root"},
		{`<a>`, "root"},
		{`<a/><b/>`, "multiple root"},
		{`</b>`, "unexpected end"},
		{`<a>SECRET</b>`, "mismatched XML"},
		{`<a/>SECRET`, "outside"},
		{`<a>&SECRET;</a>`, "malformed"},
		{`<a SECRET="1" SECRET="2"/>`, "duplicate attribute"},
		{`<a x='SECRET'y="2"/>`, "missing whitespace"},
		{`<?hint!SECRET?><a/>`, "instruction"},
		{`<a xmlns:x="urn:a" xmlns:y="urn:a" x:id="1" y:id="2"/>`, "duplicate attribute"},
		{`<a xmlns:p="a" xmlns:p="b"/>`, "duplicate namespace"},
		{`<p:a/>`, "undeclared prefix"},
		{`<a p:x="1"/>`, "undeclared prefix"},
		{`<a><b xmlns:p="urn:p"/><p:c/></a>`, "undeclared prefix"},
		{`<a xmlns:xml="urn:x"/>`, "binding"},
		{`<a xmlns:p=""/>`, "binding"},
		{`<a xmlns="${input}"/>`, "binding"},
		{`<a xmlns="http://www.w3.org/XML/1998/namespace"/>`, "binding"},
		{`<a xmlns:xmlns="urn:x"/>`, "binding"},
		{`<a xmlns:p="http://www.w3.org/2000/xmlns/"/>`, "binding"},
		{`<p:1a xmlns:p="urn:p"/>`, "element name"},
		{`<!DOCTYPE a SYSTEM "SECRET"><a/>`, "DTD"},
		{`<?xml version='1.0' encoding='ISO-8859-1'?><a/>`, "encoding"},
		{`<a><?xml version="1.0"?></a>`, "declaration"},
		{"<a>\xff</a>", "malformed"},
		{"<!--\xff--><a/>", "comment"},
		{"<?hint \x00?><a/>", "instruction"},
		{strings.Repeat("<a>", 129), "nesting"},
	} {
		out, err := renderXML([]byte(tc.doc), func(s string) (string, error) { return s, nil })
		if err == nil || out != "" || !strings.Contains(err.Error(), tc.reason) || !strings.Contains(err.Error(), "line ") || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("expected safe %q diagnostic for %q, got %q %v", tc.reason, tc.doc, out, err)
		}
	}
}

func TestXMLExpansionError(t *testing.T) {
	for _, doc := range []string{"<a>\n<b>${input}</b></a>", "<a>\n<b id='${input}'/></a>"} {
		for _, value := range []string{"\x00", "\xff", ""} {
			_, err := renderXML([]byte(doc), func(s string) (string, error) {
				if s != "${input}" {
					return s, nil
				}
				if value == "" {
					return "", errors.New("missing placeholder")
				}
				return value, nil
			})
			if err == nil || !strings.Contains(err.Error(), "line 2, column ") {
				t.Errorf("expected error on line 2, got %v", err)
			}
		}
	}
}

func FuzzRenderXML(f *testing.F) {
	f.Add(`<d a="${v}">${v}</d>`)
	f.Add(`<a xmlns="urn:a"><![CDATA[${v}]]></a>`)
	f.Add(`<p:x/>`)
	f.Fuzz(func(t *testing.T, doc string) {
		result, err := renderXML([]byte(doc), func(s string) (string, error) {
			return strings.ReplaceAll(s, "${v}", `</a> & "'`), nil
		})
		if err == nil {
			if err := xml.Unmarshal([]byte(result), new(struct{})); err != nil {
				t.Fatalf("invalid rendered XML: %v", err)
			}
		}
	})
}
