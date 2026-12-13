package assertion

import (
	"fmt"
	"strings"
	"testing"
)

func TestXMLComparison(t *testing.T) {
	for _, tc := range []struct{ name, want, got, diagnostic string }{
		{"indentation", "<receipt>\n  <reference>A &amp; B</reference>\n</receipt>", "<receipt><reference>A &amp; B</reference></receipt>", ""},
		{"equivalent", `<a:r xmlns:a="urn:x" a:k="b" id="0">A &amp; B</a:r>`, `<?xml version="1.0"?><r xmlns="urn:x" xmlns:b="urn:x" id="0" b:k="b">A<!--x--><![CDATA[ & ]]><?a test?>B</r>`, ""},
		{"different namespace", `<a xmlns="urn:x"/>`, `<a xmlns="urn:private"/>`, "node name mismatch"},
		{"different attribute namespace", `<a xmlns:x="urn:x" x:k="0"/>`, `<a k="0"/>`, "attribute mismatch"},
		{"different attribute", `<a id="1"/>`, `<a id="private"/>`, "attribute mismatch"},
		{"order", "<a><b/><c/></a>", "<a><c/><b/></a>", "/*/node()[1]: node name mismatch"},
		{"text", "<a><b>B</b></a>", "<a><b>private</b></a>", "/*/node()[1]/node()[1]: text mismatch"},
		{"mixed", "<a>A <b/> C</a>", "<a>A<b/> C</a>", "text mismatch"},
		{"space only", "<a> </a>", "<a/>", "children"},
		{"preserve", `<a xml:space="preserve"><b> <c/></b></a>`, `<a xml:space="preserve"><b><c/></b></a>`, "children"},
		{"trailing root", "<a/>", "<a/><private/>", "invalid XML"},
		{"undeclared prefix", "<a/>", "<private:a/>", "invalid XML"},
		{"DTD", "<a/>", "<!DOCTYPE private><a/>", "invalid XML"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := MatchXML(tc.want, tc.got)
			if strings.Contains(fmt.Sprint(err), "private") {
				t.Fatal("diagnostic exposed XML data")
			}
			if (err == nil) != (tc.diagnostic == "") || err != nil && !strings.Contains(err.Error(), tc.diagnostic) {
				t.Fatalf("expected %q, got %v", tc.diagnostic, err)
			}
		})
	}
}
