package postgresql

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stepport/stepport-go/internal/assertion"
	"github.com/stepport/stepport-go/internal/fixture"
)

func TestSnapshotCellValues(t *testing.T) {
	for _, tc := range []struct {
		kind Type
		raw  string
		want any
	}{
		{UUID, "ABBBBBBB-BBBB-4BBB-8BBB-BBBBBBBBBBBB", "abbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"},
		{BigInt, "9223372036854775807", json.Number("9223372036854775807")},
		{Numeric, "9007199254740993.1000", json.Number("9007199254740993.1000")},
		{Text, "${other}", "${other}"},
		{Text, "", ""},
		{Boolean, "t", true},
		{Boolean, "f", false},
		{Date, "2024-02-29", "2024-02-29"},
		{TimestampTZ, "2026-01-02 03:04:05.600000+00", "2026-01-02T03:04:05.6Z"},
		{JSON, "null", map[string]any{"json": nil}},
		{JSONB, `[9007199254740993.00,false,null]`, map[string]any{"json": []any{json.Number("9007199254740993.00"), false, nil}}},
	} {
		raw := []byte(tc.raw)
		_, got, ok := tc.kind.actualCell(raw, true)
		clear(raw) // pgx only guarantees its buffer until the next row.
		if !ok || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("did not preserve the actual %s value", tc.kind)
		}
		if _, value, ok := tc.kind.actualCell(nil, true); !ok || value != nil {
			t.Errorf("lost SQL NULL for %s", tc.kind)
		}
	}
}

// Each actual value is a PostgreSQL text field, or null for SQL NULL.
// Decode the fixture separately so large numbers retain their original digits.
func TestPortableValues(t *testing.T) {
	data, err := os.ReadFile("../spec/postgresql-values.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Outcome    string
		Type             Type
		Nullable         bool
		Expected, Actual json.RawMessage
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatal("invalid PostgreSQL value cases", err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			value, err := fixture.Decode(tc.Expected)
			if err != nil {
				t.Fatal(err)
			}
			var text *string
			if err := json.Unmarshal(tc.Actual, &text); err != nil {
				t.Fatal(err)
			}
			var raw []byte
			if text != nil {
				raw = []byte(*text)
			}
			want, expectedOK := tc.Type.expectedCell(value, tc.Nullable)
			got, _, actualOK := tc.Type.actualCell(raw, tc.Nullable)
			outcome := "match"
			switch {
			case !expectedOK && !actualOK:
				t.Fatal("both sides rejected")
			case !expectedOK:
				outcome = "invalidExpected"
			case !actualOK:
				outcome = "invalidActual"
			case got != want:
				outcome = "mismatch"
			}
			if outcome != tc.Outcome {
				t.Errorf("got %s, want %s", outcome, tc.Outcome)
			}
		})
	}
}

func TestResultTypes(t *testing.T) {
	for kind, oid := range map[Type]uint32{
		UUID: pgtype.UUIDOID, BigInt: pgtype.Int8OID, Text: pgtype.TextOID,
		Boolean: pgtype.BoolOID, Numeric: pgtype.NumericOID, Date: pgtype.DateOID,
		TimestampTZ: pgtype.TimestamptzOID, JSON: pgtype.JSONOID, JSONB: pgtype.JSONBOID,
	} {
		if kind.resultOID() != oid {
			t.Errorf("incorrect OID for %s", kind)
		}
		if (kind.oid() != 0) != (kind == UUID || kind == BigInt || kind == Text) {
			t.Errorf("unexpected binding support for %s", kind)
		}
		for _, nullable := range []bool{false, true} {
			want, expectedOK := kind.expectedCell(nil, nullable)
			got, _, actualOK := kind.actualCell(nil, nullable)
			if expectedOK != nullable || actualOK != nullable || got != want {
				t.Errorf("incorrect nullability for %s", kind)
			}
		}
	}
}

func TestDecimalKeysAgreeWithCore(t *testing.T) {
	values := []json.Number{
		"0", "-0.0", "0E-4096", "1e-4096", "0.1e-4095", "1e4096", "10E4095",
		"-12.30", "-1230e-2", "12.3", "12300", "1.2300e4", "0.00123e7",
		"9007199254740992", "9007199254740993", "1.0000000000000000001", "1",
		json.Number("1." + strings.Repeat("0", 4094)),
	}
	core := assertion.Comparison{Literal: true}
	for _, a := range values {
		left, ok := Numeric.expectedCell(a, false)
		if !ok || len(left) > 32 {
			t.Fatal("rejected a valid number or expanded its exponent")
		}
		for _, b := range values {
			right, _, ok := Numeric.actualCell([]byte(b), false)
			if !ok || (left == right) != (core.Match(a, b) == nil) {
				t.Fatal("decimal comparison differs from the exact core comparison")
			}
		}
	}
}

func TestInvalidCells(t *testing.T) {
	for kind, values := range map[Type][]any{
		"unknown": {nil, "x"},
		Text:      {1, false, "\xff", "\x00"},
		BigInt:    {json.Number("1.5"), true},
		Boolean:   {1, "t"},
		Numeric: {
			true, 0.1, math.NaN(), json.Number(""), "01", " 1", "1.", ".01", "+2", "1/3",
			"NaN", "-Infinity", "0e-4097", "1e99999999999999999", strings.Repeat("1", 4097),
		},
		Date: {123, "0000-01-01", "10000-01-01", "2026-1-01", "2026-01-01T00:00:00Z"},
		TimestampTZ: {
			"0000-01-01T00:00:00Z", "0001-01-01T00:00:00+01:00", "9999-12-31T23:59:59-01:00",
			"2026-01-01T00:00:00+24:00", "2026-01-01T00:00:00+01:60", "2026-01-01T00:00:00,1Z",
			"2026-01-01T0:00:00Z", "2026-02-29T00:00:00Z", "2026-01-01T24:00:00Z",
		},
		JSON: {"null", map[string]any{"json": []any{1.25}}, map[string]any{"json": "\xff"}},
	} {
		for _, v := range values {
			if _, ok := kind.expectedCell(v, true); ok {
				t.Errorf("accepted invalid %s expectation of type %T", kind, v)
			}
		}
	}
	for kind, values := range map[Type][]string{
		"unknown":   {"x"},
		Boolean:     {"true", "1", ""},
		BigInt:      {"9223372036854775808", "01", "1e2"},
		Text:        {"\x00", "\xff"},
		TimestampTZ: {"2026-01-01 00:00:00", "2026-01-01 00:00:00.0000001+00"},
		JSONB:       {"", "\"\xff\"", "\"\\uD800\""},
	} {
		for _, v := range values {
			if _, _, ok := kind.actualCell([]byte(v), true); ok {
				t.Errorf("accepted invalid %s result", kind)
			}
		}
	}
}

func TestJSONTemplateValues(t *testing.T) {
	items := []any{json.Number("1.00"), uint64(math.MaxUint64)}
	value := map[string]any{"json": items}
	want, ok := JSONB.expectedCell(value, false)
	got, _, valid := JSONB.actualCell([]byte("[1,18446744073709551615]"), false)
	if !ok || !valid || got != want || items[0] != json.Number("1.00") {
		t.Fatal("lost precision or mutated a scenario value")
	}
	var nested any = true
	for range 128 {
		nested = []any{nested}
	}
	value["json"] = nested
	if _, ok := JSON.expectedCell(value, false); !ok {
		t.Fatal("rejected the nesting limit")
	}
	value["json"] = map[string]any{"extra": nested}
	if _, ok := JSON.expectedCell(value, false); ok {
		t.Fatal("accepted excessive nesting")
	}
}
