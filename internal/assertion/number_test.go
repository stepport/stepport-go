package assertion

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

func FuzzPaymentTolerance(f *testing.F) {
	f.Add(int64(0), int64(0), uint64(0))
	f.Add(int64(-1), int64(99), uint64(100))
	f.Add(int64(1<<53), int64(1<<53+1), uint64(0))
	f.Add(int64(math.MaxInt64), int64(math.MinInt64), uint64(math.MaxUint64))
	f.Fuzz(func(t *testing.T, expected, actual int64, cents uint64) {
		// The distance fits uint64 even across zero. Subtract in unsigned
		// arithmetic to avoid overflowing int64 at the extremes.
		distance := uint64(max(expected, actual)) - uint64(min(expected, actual))
		want := distance <= cents
		got, err := closeNumber(
			json.Number(fmt.Sprintf("%de-2", expected)),
			json.Number(fmt.Sprintf("%dE-2", actual)),
			json.Number(fmt.Sprintf("%d.%02d", cents/100, cents%100)),
		)
		if err != nil || got != want {
			t.Fatalf("distance %d cents, tolerance %d cents: got %v, %v, want %v", distance, cents, got, err, want)
		}
	})
}

func TestNumberTypes(t *testing.T) {
	for _, tc := range []struct {
		input any
		want  json.Number
	}{
		{int(1), "1"}, {int8(-2), "-2"}, {int16(-3), "-3"}, {int32(4), "4"},
		{int64(math.MinInt64), "-9223372036854775808"},
		{uint(5), "5"}, {uint8(6), "6"}, {uint16(7), "7"}, {uint32(8), "8"},
		{uint64(math.MaxUint64), "18446744073709551615"},
		{float32(0.1), "0.1"}, {float64(0.1), "0.1"},
		{math.SmallestNonzeroFloat64, "5e-324"},
		{json.Number("1.234567890123456789e-5000"), "1.234567890123456789e-5000"},
	} {
		if got, ok := number(tc.input); !ok || got != tc.want {
			t.Errorf("number(%T) = %q, %v, want %q", tc.input, got, ok, tc.want)
		}
	}
	for _, input := range []any{
		"123", true, nil, []any{}, map[string]any{}, math.Inf(1), float32(math.Inf(-1)), math.NaN(),
		json.Number(""), json.Number("01"), json.Number("1/3"), json.Number("0x11"),
	} {
		if _, ok := number(input); ok {
			t.Errorf("accepted invalid number %v", input)
		}
	}
}

func TestCloseNumber(t *testing.T) {
	for _, tc := range []struct {
		want, got, tolerance json.Number
		match                bool
	}{
		{"-0", "0e+42", "", true},
		{"-12.30", "-1230E-2", "", true},
		{"9007199254740992", "9007199254740993", "", false},
		{"0.123456789012345678901", "0.123456789012345678902", "0", false},
		{"1e4096", "10e4095", "", true},
		{"1e-4096", "0", "", false},
		{"1", json.Number("1." + strings.Repeat("0", 4094)), "", true},
		{"1.2", "1.1", "0.1", true},
		{"1.1", "1.2", "0.1", true},
		{"-0.1", "0.2", "0.29999999999999999999", false},
		{"1e-4096", "2e-4096", "1e-4096", true},
		{"1", "1", "-0", true},
	} {
		match, err := closeNumber(tc.want, tc.got, tc.tolerance)
		if err != nil || match != tc.match {
			t.Errorf("closeNumber(%q, %q, %q) = %v, %v, want %v", tc.want, tc.got, tc.tolerance, match, err, tc.match)
		}
	}
}

func TestInvalidComparisonNumbers(t *testing.T) {
	for _, tc := range []struct {
		want, got, tolerance json.Number
		reason               string
	}{
		{"", "0", "", "invalid JSON number"},
		{"1", "45/private", "", "invalid JSON number"},
		{"1", "1", "1/2", "numeric tolerance"},
		{"1", "1", "-1e-4096", "nonnegative"},
		{"1e4097", "1e4097", "", "exponent"},
		{"0", "0E-4097", "", "exponent"},
		{"1", "1", "1e999999999999999999999", "exponent"},
		{json.Number(strings.Repeat("9", 4097)), "1", "", "exceeds"},
	} {
		match, err := closeNumber(tc.want, tc.got, tc.tolerance)
		if match || err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("expected failure containing %q, got %v, %v", tc.reason, match, err)
			continue
		}
		for _, n := range []json.Number{tc.want, tc.got, tc.tolerance} {
			if len(n) > 1 && strings.Contains(err.Error(), n.String()) {
				t.Errorf("unexpected value in error %q", err)
			}
		}
	}
}
