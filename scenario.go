package stepport

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strconv"
	"strings"
	"time"
)

// Scenario shares values between steps and extensions in one scenario.
// Use it sequentially. Concurrent scenarios must have independent sources
// or use a clock and reader that are safe for concurrent calls.
type Scenario struct {
	values     map[string]any
	fixtures   string
	functions  map[string]func(*Scenario) (any, error)
	matchers   map[string]func(any) bool
	assertions assertionConfig
	active     map[string]bool
	secrets    []string
	now        func() time.Time
	random     io.Reader
	cleanups   []func(context.Context) error
}

func newScenario(now func() time.Time, random io.Reader) *Scenario {
	return &Scenario{values: make(map[string]any), now: now, random: random}
}

func validKey(key string) bool {
	return key != "" && strings.TrimSpace(key) == key && !strings.ContainsAny(key, ".[]")
}

// Set replaces a top-level value. It copies objects (map[string]any) and
// arrays ([]any) recursively, preserving numbers including json.Number.
// Nil maps and slices mean null. Cycles and nesting beyond 1000 levels
// are rejected without changing the previous value.
func (s *Scenario) Set(key string, value any) error {
	if !validKey(key) {
		return fmt.Errorf("invalid scenario key %q", key)
	}
	copied, err := copyValue(value, 0)
	if err != nil {
		return fmt.Errorf("set scenario key %q: %w", key, err)
	}
	s.values[key] = copied
	return nil
}

// Get returns a copy of a top-level value. A stored null returns (nil, true).
func (s *Scenario) Get(key string) (any, bool) {
	value, found := s.values[key]
	copied, _ := copyValue(value, 0) // Set already validated the entire tree.
	return copied, found
}

// Delete removes a top-level value if present.
func (s *Scenario) Delete(key string) {
	delete(s.values, key)
}

// Resolve returns a copy of a value selected by fields and zero-based array
// indices, for example "payments[0].customer.id".
func (s *Scenario) Resolve(path string) (any, error) {
	var value any = s.values
	for field := range strings.SplitSeq(path, ".") {
		key, indices, indexed := strings.Cut(field, "[")
		if !validKey(key) {
			return nil, fmt.Errorf("resolve %q: invalid field %q", path, key)
		}
		object, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("resolve %q: expected object before field %q", path, key)
		}
		value, ok = object[key]
		if !ok {
			return nil, fmt.Errorf("resolve %q: missing field %q", path, key)
		}
		if !indexed {
			continue
		}
		for part := range strings.SplitSeq(indices, "[") {
			digits, closed := strings.CutSuffix(part, "]")
			index, err := strconv.ParseUint(digits, 10, 64)
			if !closed || err != nil {
				return nil, fmt.Errorf("resolve %q: invalid array index, expected [0] or another unsigned index", path)
			}
			array, ok := value.([]any)
			if !ok {
				return nil, fmt.Errorf("resolve %q: expected array before index %d", path, index)
			}
			if index >= uint64(len(array)) {
				return nil, fmt.Errorf("resolve %q: index %d out of range for length %d", path, index, len(array))
			}
			value = array[index]
		}
	}
	return copyValue(value, 0)
}

func copyValue(value any, depth int) (any, error) {
	// Bound recursion even for cyclic objects supplied by custom steps.
	if depth > 1000 {
		return nil, errors.New("cyclic value or nesting exceeds 1000 levels")
	}
	switch v := value.(type) {
	case nil, string, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return v, nil
	case float32, float64, json.Number:
		if _, err := json.Marshal(v); err != nil || v == json.Number("") {
			return nil, errors.New("expected a valid, finite number")
		}
		return v, nil
	case map[string]any:
		if v == nil {
			return nil, nil
		}
		object := make(map[string]any, len(v))
		for key, item := range v {
			copied, err := copyValue(item, depth+1)
			if err != nil {
				return nil, err
			}
			object[key] = copied
		}
		return object, nil
	case []any:
		if v == nil {
			return nil, nil
		}
		array := make([]any, len(v))
		for i, item := range v {
			copied, err := copyValue(item, depth+1)
			if err != nil {
				return nil, err
			}
			array[i] = copied
		}
		return array, nil
	default:
		return nil, fmt.Errorf("unsupported scenario value type %T", value)
	}
}

// Now returns the current time according to the scenario clock.
func (s *Scenario) Now() time.Time {
	return s.now()
}

// UUID generates a random version 4 UUID.
func (s *Scenario) UUID() (string, error) {
	var id [16]byte
	if _, err := io.ReadFull(s.random, id[:]); err != nil {
		return "", fmt.Errorf("generate UUID: %w", err)
	}
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:]), nil
}

// RandomInt draws a uniform integer in [0, max) from the scenario reader.
func (s *Scenario) RandomInt(max int) (int, error) {
	if max <= 0 {
		return 0, errors.New("random integer upper bound must be positive")
	}
	n, err := rand.Int(s.random, big.NewInt(int64(max)))
	if err != nil {
		return 0, fmt.Errorf("generate random integer: %w", err)
	}
	return int(n.Int64()), nil
}
