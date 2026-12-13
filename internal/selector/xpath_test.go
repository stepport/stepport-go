package selector

import (
	"reflect"
	"strings"
	"testing"
)

func TestXPath(t *testing.T) {
	const document = `<a:root xmlns:a="urn:root" xmlns="urn:group" xml:lang="pt">
		<g><x id="a">A &amp; B</x><other/><x id="b">C</x></g>
		<g><x id="c"/><x id="d" a:id="e">D</x></g>
		<g xmlns=""><ação>literal ${name}</ação><x/></g>
		<g xmlns:a="urn:other"><a:x>a<![CDATA[b]]>c<!--comment-->d<?hint e?>f<n>g</n>h</a:x></g>
	</a:root>`
	ns := map[string]string{"r": "urn:root", "g": "urn:group", "x": "urn:other"}
	for _, tc := range []struct {
		path string
		want []any
	}{
		{"/root", []any{}},
		{"/r:root/@xml:lang", []any{"pt"}},
		{"/r:root/g:g", []any{"A & BC", "D", "abcdfgh"}},
		{"/*/g:g/g:x", []any{"A & B", "C", "", "D"}},
		{"/*/g:g/g:x/@id", []any{"a", "b", "c", "d"}},
		{"/*/g:g/g:x/@r:id", []any{"e"}},
		{"/*/g:g/g:x[2]/@id", []any{"b", "d"}},
		{"/*/g:g/*[2]/@id", []any{"d"}},
		{"/*/g:g[2]/g:x[1]/text()", []any{}},
		{"/*/g:g[2]/g:x[2]/text()", []any{"D"}},
		{"/*[2]", []any{}},
		{"/*/*[3]/ação", []any{"literal ${name}"}},
		{"/*/*[3]/x", []any{""}},
		{"/*/g:g/x:x/text()", []any{"abc", "d", "f", "h"}},
		{"/*/g:g/x:x", []any{"abcdfgh"}},
		{"/*/g:g/x:x/g:n", []any{"g"}},
		{"/*/g:g/r:x", []any{}},
	} {
		got, err := XPath(document, tc.path, ns)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("XPath(%q) = %#v, %v, want %#v", tc.path, got, err, tc.want)
		}
	}
}

func TestXPathInvalid(t *testing.T) {
	for _, path := range []string{
		"", "/", "x", "//x", "/x/", "/x//y", "/x/.", "/x/..", "/x[@id]", "/x[0]", "/x[01]",
		"/x[-1]", "/x[+1]", "/x[ 1 ]", "/x[2147483648]", "/x[1][1]", "/x[@id='secret']",
		"/x/secret()", "/x/a:b:c", "/x/@y/z", "/x/@a[1]", "/x/text()/x", "/text()", "/@a",
		"/x/@*", "/x/@xmlns", "/x/p:*", "/x/missing:y", "/x/@missing:y", "/x/1a", "/x/\xff",
		strings.Repeat("/x", 129), "/" + strings.Repeat("x", 4096),
	} {
		got, err := XPath("<root/>", path, nil)
		if got != nil || err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("expected safe syntax error for %q, got %#v, %v", path, got, err)
		}
	}
	for _, ns := range []map[string]string{
		{"": "urn:a"}, {"a:b": "urn:a"}, {"a": ""}, {"a": "urn:a b"}, {"xmlns": "urn:a"},
		{"xml": "urn:a"}, {"a": xmlNamespace}, {"a": "http://www.w3.org/2000/xmlns/"},
	} {
		if _, err := XPath("<x/>", "/x", ns); err == nil {
			t.Errorf("accepted invalid namespace bindings %v", ns)
		}
	}
}

func TestXPathValidatesWholeDocument(t *testing.T) {
	for _, document := range []string{
		`<x>secret</x><extra/>`, `<x>secret</y>`, `<!DOCTYPE x SYSTEM "secret"><x/>`,
		`<p:x>secret</p:x>`, `<x><unselected a="1" a="2"/></x>`, strings.Repeat("<x>", 129),
		"<x>" + strings.Repeat("a", 1<<20) + "</x>",
	} {
		got, err := XPath(document, "/x", nil)
		if got != nil || err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("expected safe XML error, got %d matches, %v", len(got), err)
		}
	}
}

func FuzzXPath(f *testing.F) {
	f.Add("<a><x id='1'>t</x></a>", "/a/x/@id")
	f.Add("<a><![CDATA[b]]><x/>c</a>", "/a/text()")
	f.Add("<p:x/>", "//x")
	f.Fuzz(func(t *testing.T, document, path string) {
		got, err := XPath(document, path, nil)
		if err != nil && got != nil {
			t.Error("returned partial results on failure")
		}
	})
}
