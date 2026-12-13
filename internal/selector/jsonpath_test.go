package selector

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestJSONPath(t *testing.T) {
	root := map[string]any{
		"items": []any{
			map[string]any{"id": json.Number("9007199254740993")},
			map[string]any{},
			map[string]any{"id": nil},
		},
		"group":         map[string]any{"ã": []any{4, 5}, "b": []any{3}, "a": []any{1, 2}},
		"":              false,
		"0":             "zero",
		"💸é9":           true,
		"key.with.dots": 42,
		`a'"b`:          7,
		"\n/\\\x00]":    "escaped",
	}
	for _, tc := range []struct {
		path string
		want []any
	}{
		{"$", []any{root}},
		{"$.items[0].id", []any{json.Number("9007199254740993")}},
		{"$.items[-3].id", []any{json.Number("9007199254740993")}},
		{"$.items[-1].id", []any{nil}},
		{"$.items[*].id", []any{json.Number("9007199254740993"), nil}},
		{"$ \n .group [\t*\r ].*", []any{1, 2, 3, 4, 5}},
		{"$.group.*[ -1 ]", []any{2, 3, 5}},
		{"$.items[-4]", []any{}},
		{"$.items[3]", []any{}},
		{"$.items[9007199254740991]", []any{}},
		{"$.items[-9007199254740991]", []any{}},
		{"$.items['0']", []any{}},
		{"$.items.id", []any{}},
		{"$.items[0].id.*", []any{}},
		{"$.items[*].missing", []any{}},
		{"$[0]", []any{}},
		{"$['0']", []any{"zero"}},
		{"$['']", []any{false}},
		{"$.💸é9", []any{true}},
		{`$["\ud83d\udcb8\u00E99"]`, []any{true}},
		{`$['key.with.dots']`, []any{42}},
		{`$['a\'"b']`, []any{7}},
		{`$["a'\"b"]`, []any{7}},
		{`$['\n\/\\\u0000]']`, []any{"escaped"}},
	} {
		got, err := JSONPath(root, tc.path)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("JSONPath(%q) = %#v, %v, want %#v", tc.path, got, err, tc.want)
		}
	}
}

func TestJSONPathInvalid(t *testing.T) {
	for _, path := range []string{
		"", " $", ".a", "$ ", "$.key ", "$.", "$..id", "$. key", "$.0", "$.a-b", "$[", "$[]", "$[*",
		"$[key]", "$[+1]", "$[01]", "$[-0]", "$[-01]", "$[1.0]", "$[1 2]", "$[9007199254740992]",
		"$[-9007199254740992]", "$[0:2]", "$['x', 'y']", "$[?@.id]", "$.missing..secret",
		"$['secret'", "$['secret\n']", "$['\xff']", `$['secret\`, `$['\"']`, `$["\'"]`,
		`$['\uD800']`, `$["\uDFFF"]`, `$['\u01X2']`, `$["\x00"]`,
		"$" + strings.Repeat(".x", 129), "$." + strings.Repeat("x", 4095),
	} {
		got, err := JSONPath(nil, path)
		if got != nil || err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("expected a safe syntax error for %q, got %#v, %v", path, got, err)
		}
	}
}

func TestJSONPathExpansionLimit(t *testing.T) {
	large := make([]any, 1<<20+1)
	if _, err := JSONPath(large, "$[*]"); err == nil {
		t.Error("expected a selection limit error")
	}
}

func FuzzJSONPath(f *testing.F) {
	for _, seed := range []string{"$", ".abc", "$['a']", "$.a[0]", `$["\"]`, "\té😀'.[\n"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		// Exercise malformed paths and independently generate valid quoted names.
		_, _ = JSONPath(nil, s)
		if len(s) > 512 || !utf8.ValidString(s) {
			return
		}
		name, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		got, err := JSONPath(map[string]any{s: true}, "$["+string(name)+"]")
		if err != nil || len(got) != 1 || got[0] != true {
			t.Fatalf("failed to select quoted name %q: %v, %v", s, got, err)
		}
	})
}
