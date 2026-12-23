package commandfixture

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCommandText(t *testing.T) {
	if !ShortString(strings.Repeat("x", 255)) || !HeaderName("_schema-version") {
		t.Fatal("rejected valid AMQP fields")
	}
	for _, text := range []string{"", " ", strings.Repeat("é", 128), "bad\x00", "bad\r", "bad\n", "\xff"} {
		if ShortString(text) {
			t.Error("accepted invalid property")
		}
	}
	for _, name := range []string{"", "x-death", "X-Death", "1version", strings.Repeat("a", 64), "a.b"} {
		if HeaderName(name) {
			t.Error("accepted invalid application header name")
		}
	}
}

func TestHeaderTypes(t *testing.T) {
	for _, test := range []struct {
		kind        string
		value, want any
	}{
		{"void", nil, nil},
		{"longstr", "alpha", "alpha"},
		{"bool", false, false},
		{"int8", json.Number("-128"), int8(-128)},
		{"int16", int(128), int16(128)},
		{"int32", json.Number("2147483647"), int32(2147483647)},
		{"int64", json.Number("9007199254740993"), int64(9007199254740993)},
	} {
		if got, ok := Header(test.kind, test.value); !ok || got != test.want {
			t.Errorf("%s: got %T(%v), want %T(%v)", test.kind, got, got, test.want, test.want)
		}
	}
	for _, test := range []struct {
		kind  string
		value any
	}{
		{"longstr", "\xff"}, {"int8", 128}, {"int32", "1"}, {"int64", json.Number("not-a-number")}, {"uint8", 1}, {"void", false},
	} {
		if _, ok := Header(test.kind, test.value); ok {
			t.Errorf("accepted invalid %s", test.kind)
		}
	}
}
