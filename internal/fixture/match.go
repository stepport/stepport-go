package fixture

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"regexp"
	"slices"

	"github.com/stepport/stepport-go/internal/redact"
)

var simpleKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
var uuid = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Match compares JSON trees strictly, with ordered arrays and a UUID matcher.
// Report the first mismatch in stable path order. Never echo response strings.
func Match(expected, actual any) error {
	return match("$", expected, actual)
}

func match(path string, expected, actual any) error {
	switch want := expected.(type) {
	case map[string]any:
		got, ok := actual.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: expected an object", path)
		}
		for _, k := range slices.Sorted(maps.Keys(want)) {
			item, exists := got[k]
			if !exists {
				return fmt.Errorf("%s.%s: missing field", path, k)
			}
			if err := match(path+"."+k, want[k], item); err != nil {
				if redact.SensitiveKey(k) {
					return fmt.Errorf("%s.%s: value mismatch", path, k)
				}
				return err
			}
		}
		if len(got) != len(want) {
			for _, k := range slices.Sorted(maps.Keys(got)) {
				if _, ok := want[k]; !ok {
					if simpleKey.MatchString(k) && len(k) <= 80 {
						return fmt.Errorf("%s.%s: unexpected field", path, k)
					}
					return fmt.Errorf("%s: unexpected field", path)
				}
			}
		}
		return nil
	case []any:
		got, ok := actual.([]any)
		if !ok {
			return fmt.Errorf("%s: expected an array", path)
		}
		if len(got) != len(want) {
			return fmt.Errorf("%s: expected %d items, got %d", path, len(want), len(got))
		}
		for i := range want {
			if err := match(fmt.Sprintf("%s[%d]", path, i), want[i], got[i]); err != nil {
				return err
			}
		}
		return nil
	case string:
		if want == "#{uuid}" {
			s, ok := actual.(string)
			if !ok || !uuid.MatchString(s) {
				return fmt.Errorf("%s: expected a UUID", path)
			}
			return nil
		}
	case json.Number, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		// A whole placeholder may come from Scenario.Set as a native number.
		if got, ok := actual.(json.Number); ok {
			want := json.Number(fmt.Sprint(want))
			if got == want {
				return nil
			}
			a, aOK := new(big.Rat).SetString(string(want))
			b, bOK := new(big.Rat).SetString(string(got))
			if aOK && bOK && a.Cmp(b) == 0 {
				return nil
			}
			return fmt.Errorf("%s: expected %s, got %s", path, want, got)
		}
	}
	if expected != actual {
		return fmt.Errorf("%s: value mismatch", path)
	}
	return nil
}
