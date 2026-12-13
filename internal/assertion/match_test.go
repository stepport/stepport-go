package assertion

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stepport/stepport-go/internal/fixture"
)

func TestMatch(t *testing.T) {
	for _, tc := range []struct{ want, got, mismatch string }{
		{`{"code":"#{uuid}","v":1.0}`, `{"v":1e0,"code":"12caef12-1234-4fa5-be1c-aabbccddeeff"}`, ""},
		{`{"code":"#{uuid}"}`, `{"code":"bad"}`, "$.code: expected a UUID"},
		{`{"n":9007199254740993}`, `{"n":9007199254740992}`, "$.n: expected 9007199254740993, got 9007199254740992"},
		{`[null]`, `[0]`, "$[0]: value mismatch"},
		{`{"v":null}`, `{}`, "$.v: missing field"},
		{`{}`, `{"v":null}`, "$.v: unexpected field"},
		{`{}`, `{"private\n":null}`, "$: unexpected field"},
		{`{"token":2}`, `{"token":1234}`, "$.token: value mismatch"},
		{`[{"a":true}]`, `[{"a":false}]`, "$[0].a: value mismatch"},
		{`[1,2]`, `[2,1]`, "$[0]: expected 1, got 2"},
		{`[2]`, `[]`, "$: expected 1 items, got 0"},
		{`[]`, `null`, "$: expected an array"},
		{`{}`, `[]`, "$: expected an object"},
	} {
		want, err := fixture.Decode([]byte(tc.want))
		if err != nil {
			t.Fatal(err)
		}
		got, err := fixture.Decode([]byte(tc.got))
		if err != nil {
			t.Fatal(err)
		}
		err = new(Comparison).Match(want, got)
		if (err == nil) != (tc.mismatch == "") || (err != nil && err.Error() != tc.mismatch) {
			t.Errorf("match %s against %s: expected %q, got %v", tc.want, tc.got, tc.mismatch, err)
		}
	}
	if err := new(Comparison).Match(uint64(18446744073709551615), json.Number("18446744073709551615")); err != nil {
		t.Fatal(err)
	}
}
func TestInvalidExpectations(t *testing.T) {
	for _, tc := range []struct {
		expected any
		want     string
	}{
		{"#{absent}", "absent requires an object field"},
		{"#{bad", "unclosed matcher"},
		{"#{ignore:foo}", "unexpected matcher argument"},
		{"#{regex}", "invalid regular expression"},
		{[]any{"#{ignore}", "#{regex:[}"}, "$[1]: invalid regular expression"},
	} {
		err := (Comparison{UnorderedArrays: true}).Match(tc.expected, nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("expected %q, got %v", tc.want, err)
		}
	}
}

func TestBoundedDiagnostics(t *testing.T) {
	key := strings.Repeat("a", 2048)
	ctl := "name\x01"
	n := json.Number(strings.Repeat("5", 81))
	for _, tc := range []struct {
		expected, actual any
		want             string
	}{
		{map[string]any{key: []any{true}}, map[string]any{key: []any{false}}, "$[*][0]: value mismatch"},
		{map[string]any{ctl: nil}, map[string]any{}, `$["name\u0001"]: missing field`},
		{n, 5, "$: numeric value mismatch"},
		{map[string]any{"secret": 1}, map[string]any{"secret": json.Number("1e99999")}, "$.secret: comparison failed"},
	} {
		err := (Comparison{}).Match(tc.expected, tc.actual)
		if err == nil || err.Error() != tc.want {
			t.Errorf("expected %q, got %v", tc.want, err)
		}
	}
	var want, got any = 1, 2
	for range 128 {
		want, got = []any{want}, []any{got}
	}
	err := (Comparison{}).Match(want, got)
	if err == nil || len(err.Error()) > 300 || !strings.Contains(err.Error(), "...: expected 1, got 2") {
		t.Errorf("expected an abbreviated difference, got %v", err)
	}
}

func TestUnorderedBudget(t *testing.T) {
	c := Comparison{UnorderedArrays: true}
	for _, n := range []int{0, 3, 256, 257} {
		values := make([]any, n)
		if err := c.Match(values, values); (err == nil) != (n <= 256) {
			t.Fatalf("size %d: %v", n, err)
		}
	}
	nested := []any{make([]any, 256)}
	if err := c.Match(nested, nested); err == nil || !strings.Contains(err.Error(), "candidate pairs") {
		t.Fatalf("nested budget was not enforced: %v", err)
	}
}

func TestDatetime(t *testing.T) {
	for _, text := range []string{"2026-01-01T00:01:01.1234567890Z", "2026-01-01T01:02:03+24:00", "2026-01-01T0:00:00Z", "2026-01-01T00:00:00,1Z", "2026-01-01T00:00:00+01:60"} {
		if err := (Comparison{}).Match("#{datetime}", text); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
	a, b := "0001-01-01T00:00:00Z", "9999-12-31T23:59:59Z"
	if err := (Comparison{TimeTolerance: time.Duration(1<<63 - 1)}).Match(a, b); err == nil {
		t.Error("overflow treated distant instants as equal")
	}
}

// Exhaustively try small permutations as an independent oracle for overlapping
// predicates, duplicates and literal numbers in unordered comparisons.
func FuzzUnordered(f *testing.F) {
	f.Add([]byte{3, 0, 0, 1})
	f.Add([]byte{1, 2, 1, 1, 1, 2})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 12 || len(data)%2 != 0 {
			return
		}
		n := len(data) / 2
		want, got := make([]any, n), make([]any, n)
		for i := range n {
			want[i], got[i] = int(data[i]%4), int(data[i+n]%3)
			if want[i] == 3 {
				want[i] = "#{ignore}"
			}
		}
		var possible func(int) bool
		possible = func(i int) bool {
			if i == n {
				return true
			}
			for j := i; j < n; j++ {
				if want[i] != "#{ignore}" && want[i] != got[j] {
					continue
				}
				got[i], got[j] = got[j], got[i]
				ok := possible(i + 1)
				got[i], got[j] = got[j], got[i]
				if ok {
					return true
				}
			}
			return false
		}
		err := (Comparison{UnorderedArrays: true}).Match(want, got)
		if possible(0) != (err == nil) {
			t.Fatalf("unexpected result for %v vs %v: %v", want, got, err)
		}
	})
}
