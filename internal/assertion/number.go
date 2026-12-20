package assertion

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// Compare native numbers as they appear on the wire. In particular, widening
// a float32 before formatting it would introduce extra decimal digits.
func number(v any) (json.Number, bool) {
	switch v.(type) {
	case json.Number, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		data, err := json.Marshal(v)
		// encoding/json marshals an empty json.Number as zero.
		if err == nil && v != json.Number("") {
			return json.Number(data), true
		}
	}
	return "", false
}

// Bound both parsing and exponent expansion before allocating large integers.
func decimal(n json.Number) (*big.Rat, error) {
	if len(n) > 4096 {
		return nil, errors.New("number exceeds 4096 bytes")
	}
	if _, ok := number(n); !ok {
		return nil, errors.New("invalid JSON number")
	}
	if i := strings.IndexAny(n.String(), "eE"); i >= 0 {
		exponent, err := strconv.ParseInt(n.String()[i+1:], 10, 32)
		if err != nil || exponent < -4096 || exponent > 4096 {
			return nil, errors.New("number exponent outside [-4096, 4096]")
		}
	}
	value, ok := new(big.Rat).SetString(n.String())
	if !ok {
		return nil, errors.New("invalid decimal")
	}
	return value, nil
}

func closeNumber(expected, actual, tolerance json.Number) (bool, error) {
	want, err := decimal(expected)
	if err != nil {
		return false, fmt.Errorf("expected number: %w", err)
	}
	got, err := decimal(actual)
	if err != nil {
		return false, fmt.Errorf("actual number: %w", err)
	}
	if tolerance == "" {
		return want.Cmp(got) == 0, nil
	}
	limit, err := decimal(tolerance)
	if err != nil {
		return false, fmt.Errorf("numeric tolerance: %w", err)
	}
	if limit.Sign() < 0 {
		return false, errors.New("numeric tolerance must be nonnegative")
	}
	difference := new(big.Rat).Sub(want, got)
	return difference.Abs(difference).Cmp(limit) <= 0, nil
}

// IsInteger uses the same bounded decimal rules as numeric comparisons.
func IsInteger(n json.Number) bool {
	value, err := decimal(n)
	return err == nil && value.IsInt()
}
