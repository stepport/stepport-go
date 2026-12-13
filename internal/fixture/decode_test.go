package fixture

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestStructuredDocuments(t *testing.T) {
	expected := map[string]any{
		"n":      []any{json.Number("-0"), json.Number("1234567890123456789012345678901234567890"), json.Number("1.2345678901234567890"), json.Number("5e+800")},
		"values": []any{true, false, nil, "true", "12", "5e+800", "2026-12-13", "yes", "on", "off"},
		"empty":  []any{map[string]any{}, []any{}},
	}
	for _, tc := range []struct {
		name   string
		decode func([]byte) (any, error)
		input  string
	}{
		{"JSON", decodeJSON, `{
			"n":[-0,1234567890123456789012345678901234567890,1.2345678901234567890,5e+800],
			"values":[true,false,null,"true","12","5e+800","2026-12-13","yes","on","off"],
			"empty":[{},[]]
		}`},
		{"YAML", decodeYAML, `---
n: [-0, 1234567890123456789012345678901234567890, 1.2345678901234567890, 5e+800]
values: [True, FALSE, ~, "true", '12', '5e+800', 2026-12-13, yes, on, off]
empty: [{}, []]
...`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.decode([]byte(tc.input))
			if err != nil || !reflect.DeepEqual(got, expected) {
				t.Fatalf("decoded %#v, %v", got, err)
			}
		})
	}
}

func TestJSONEscapes(t *testing.T) {
	want := []any{"🚀", "\\ud800", "�"}
	got, err := decodeJSON([]byte(`["\uD83D\uDE80","\\ud800","\ufffd"]`))
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded %#v, %v", got, err)
	}
}

func TestYAMLScalars(t *testing.T) {
	data := []byte("empty:\nnulls: [null, Null, NULL, ~]\n\"true\": |-\n  1.23\n'42': no\n")
	expected := map[string]any{
		"empty": nil,
		"nulls": []any{nil, nil, nil, nil},
		"true":  "1.23",
		"42":    "no",
	}
	got, err := decodeYAML(data)
	if err != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("decoded %#v, %v", got, err)
	}
}

func TestDecoderDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		input, want string
	}{
		{`{"private":1, "priv\u0061te":2}`, "duplicate JSON key at byte 15"},
		{`[{"a":null,"a":3}]`, "duplicate JSON key at byte 12"},
		{`{"private":1,}`, "invalid JSON at byte 14"},
		{`{"v": ["private"`, "invalid JSON at byte 16"},
		{`true false`, "after JSON value at byte 6"},
		{"\"é\xff\"", "UTF-8 at byte 4"},
		{`"\uD800"`, "unpaired JSON surrogate at byte 2"},
		{`"\ud800\u0041"`, "unpaired JSON surrogate at byte 2"},
		{`{"\udfff":42}`, "unpaired JSON surrogate at byte 3"},
	} {
		_, err := decodeJSON([]byte(tc.input))
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") {
			t.Errorf("%q: expected %q, got %v", tc.input, tc.want, err)
		}
	}
	for _, tc := range []struct {
		input, want string
	}{
		{"field:\n  private: null\n  'private': true", "duplicate YAML key at line 3, column 3"},
		{"name: private\n---\nother: value", "single YAML document at line 2, column 1"},
		{"name: private\nother: [", "invalid YAML at line"},
		{"name: *private", "invalid YAML at line"},
		{"name: &private 42\nother: *private", "anchor"},
		{"name: !private value", "explicit tag"},
		{"!private {x: value}", "explicit tag"},
		{"!private key: value", "explicit tag"},
		{"<<: {x: private}", "unsupported YAML"},
		{"5e+800: private", "string key"},
		{"true: private", "string key"},
		{"? [private]\n: value\n", "string key"},
		{"# private", "invalid YAML at line"},
		{"\xff", "UTF-8"},
	} {
		_, err := decodeYAML([]byte(tc.input))
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") {
			t.Errorf("%q: expected %q, got %v", tc.input, tc.want, err)
		}
	}
	for _, n := range []string{"0o17", "012", "0xff", "1_000", "+1", ".5", ".Inf", ".nan", "3."} {
		if _, err := decodeYAML([]byte("n: " + n)); err == nil || !strings.Contains(err.Error(), "line 1, column 4") {
			t.Errorf("expected a location for non-JSON YAML number %q, got %v", n, err)
		}
	}
}

func TestDecoderNesting(t *testing.T) {
	for _, dec := range []func([]byte) (any, error){decodeJSON, decodeYAML} {
		for _, depth := range []int{128, 129} {
			data := []byte(strings.Repeat("[", depth) + "0" + strings.Repeat("]", depth))
			_, err := dec(data)
			if (err != nil) != (depth > 128) || (err != nil && !strings.Contains(err.Error(), "nesting exceeds 128")) {
				t.Errorf("depth %d: %v", depth, err)
			}
		}
	}
}

func FuzzStructuredDocuments(f *testing.F) {
	for _, input := range []string{`{"id":2,"id":null}`, `[1e400,{},[]]`, "price: -1.0100\n", "a: &a [*a]", "plain: '7'\n"} {
		f.Add(input)
	}
	f.Fuzz(func(t *testing.T, src string) {
		for _, dec := range []func([]byte) (any, error){decodeJSON, decodeYAML} {
			value, err := dec([]byte(src))
			if err != nil {
				continue
			}
			data, err := json.Marshal(value)
			if err != nil {
				t.Fatalf("cannot encode decoded tree: %v", err)
			}
			got, err := decodeJSON(data)
			if err != nil || !reflect.DeepEqual(got, value) {
				t.Fatalf("JSON round trip lost data: %v", err)
			}
		}
	})
}
