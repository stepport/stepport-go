package stepport

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestScenarioVectors(t *testing.T) {
	data, err := os.ReadFile("spec/context.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors struct {
		Values  map[string]any
		Lookups []struct {
			Path     string
			Expected any
			Error    string
		}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors.Lookups) == 0 || dec.Decode(new(any)) != io.EOF {
		t.Fatal("expected one context document with lookups")
	}
	s := newScenario(time.Now, bytes.NewReader(nil))
	for key, value := range vectors.Values {
		if err := s.Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	reasons := map[string]string{
		"missing_field":      "missing field",
		"expected_object":    "expected object",
		"expected_array":     "expected array",
		"index_out_of_range": "out of range",
		"invalid_field":      "invalid field",
		"invalid_index":      "invalid array index",
	}
	for _, lookup := range vectors.Lookups {
		got, err := s.Resolve(lookup.Path)
		if lookup.Error != "" {
			reason, ok := reasons[lookup.Error]
			if !ok || err == nil || !strings.Contains(err.Error(), lookup.Path) || !strings.Contains(err.Error(), reason) {
				t.Errorf("%s: expected %s, got %v", lookup.Path, lookup.Error, err)
			}
		} else if err != nil || !reflect.DeepEqual(got, lookup.Expected) {
			t.Errorf("%s: got %#v, %v, want %#v", lookup.Path, got, err, lookup.Expected)
		}
	}
}

func TestScenarioCopiesAndIsolatesValues(t *testing.T) {
	for _, label := range []string{"first", "second"} {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			s := newScenario(time.Now, bytes.NewReader(nil))
			if _, ok := s.Get("data"); ok {
				t.Fatal("new scenario inherited a value")
			}
			input := []any{map[string]any{"id": label}, uint64(math.MaxUint64), 42, 3.25}
			if err := s.Set("data", input); err != nil {
				t.Fatal(err)
			}
			input[0].(map[string]any)["id"] = "changed"
			got, _ := s.Get("data")
			got.([]any)[1] = nil
			obj, err := s.Resolve("data[0]")
			if err != nil {
				t.Fatal(err)
			}
			obj.(map[string]any)["id"] = "changed again"
			want := []any{map[string]any{"id": label}, uint64(math.MaxUint64), 42, 3.25}
			if got, ok := s.Get("data"); !ok || !reflect.DeepEqual(got, want) {
				t.Errorf("got %#v, want %#v", got, want)
			}
		})
	}
}

func TestScenarioNullAndDelete(t *testing.T) {
	s := newScenario(time.Now, bytes.NewReader(nil))
	if err := s.Set("data", "old"); err != nil {
		t.Fatal(err)
	}
	for _, null := range []any{nil, []any(nil), map[string]any(nil)} {
		if err := s.Set("data", null); err != nil {
			t.Fatal(err)
		}
		if value, ok := s.Get("data"); !ok || value != nil {
			t.Fatalf("stored null = %v, %t", value, ok)
		}
	}
	s.Delete("data")
	s.Delete("data")
	if value, ok := s.Get("data"); ok || value != nil {
		t.Fatalf("deleted value = %v, %t", value, ok)
	}
}

func TestScenarioRejectsInvalidInputs(t *testing.T) {
	s := newScenario(time.Now, bytes.NewReader(nil))
	for _, key := range []string{"", " ", " a", "x.y", "items[0]"} {
		if err := s.Set(key, 1); err == nil {
			t.Errorf("accepted invalid key %q", key)
		}
	}
	if err := s.Set("items", []any{"private"}); err != nil {
		t.Fatal(err)
	}
	cycle := make([]any, 1)
	cycle[0] = cycle
	for _, value := range []any{cycle, math.NaN(), math.Inf(1), json.Number(""), json.Number("01"), map[string]any{"bad": make(chan int)}} {
		if err := s.Set("items", value); err == nil {
			t.Errorf("accepted invalid value of type %T", value)
		}
	}
	if got, err := s.Resolve("items[0]"); err != nil || got != "private" {
		t.Fatalf("failed Set replaced a valid value: %v, %v", got, err)
	}
	for _, path := range []string{"", ".items", "items.", "items[]", "items[0", "items[0]x", "items[+0]", "items[18446744073709551616]", "items[0].id"} {
		if _, err := s.Resolve(path); err == nil || strings.Contains(err.Error(), "private") {
			t.Errorf("expected safe error for path %q, got %v", path, err)
		}
	}
}

func TestScenarioSources(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for range 2 {
		seed := append(bytes.Repeat([]byte{0xff}, 16), 7)
		s := newScenario(func() time.Time { return now }, bytes.NewReader(seed))
		now = now.Add(time.Second)
		if s.Now() != now {
			t.Errorf("clock = %v, want %v", s.Now(), now)
		}
		if id, err := s.UUID(); err != nil || id != "ffffffff-ffff-4fff-bfff-ffffffffffff" {
			t.Errorf("UUID = %q, %v", id, err)
		}
		if n, err := s.RandomInt(8); err != nil || n != 7 {
			t.Errorf("RandomInt(8) = %d, %v", n, err)
		}
		if _, err := s.RandomInt(0); err == nil {
			t.Error("accepted a zero upper bound")
		}
		if _, err := s.RandomInt(8); !errors.Is(err, io.EOF) {
			t.Errorf("random integer error = %v, want EOF", err)
		}
		if _, err := s.UUID(); !errors.Is(err, io.EOF) {
			t.Errorf("UUID error = %v, want EOF", err)
		}
	}
}
