package stepport

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/redact"
)

var identifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// Function registers a zero-argument placeholder such as ${invoiceID()}.
// Names are suite-wide. The function receives the active scenario.
func (r *Registry) Function(name string, fn func(*Scenario) (any, error)) {
	if r.err != nil {
		return
	}
	if !identifier.MatchString(name) || fn == nil {
		r.err = fmt.Errorf("invalid template function %q", name)
		return
	}
	if name == "uuid" || name == "now" || r.plan.functions[name] != nil {
		r.err = fmt.Errorf("duplicate template function %q", name)
		return
	}
	r.plan.functions[name] = fn
}

// Render resolves keys and values without mutating the input. A whole
// placeholder retains its type, including null, objects and arrays.
func (s *Scenario) Render(value any) (any, error) {
	v, err := fixture.Render(value, s.lookup)
	return v, s.protect(err)
}

// Interpolate renders a text field. Use $$ for a literal dollar sign.
func (s *Scenario) Interpolate(text string) (string, error) {
	v, err := fixture.String(text, s.lookup)
	return v, s.protect(err)
}

func (s *Scenario) lookup(ref string) (any, error) {
	value, err := s.resolveReference(ref)
	if err != nil {
		return nil, diagnostic.Mark(diagnostic.Reference, err)
	}
	return value, nil
}

func (s *Scenario) resolveReference(ref string) (any, error) {
	if name, ok := strings.CutPrefix(ref, "env."); ok {
		if !identifier.MatchString(name) {
			return nil, errors.New("invalid environment reference")
		}
		value, found := os.LookupEnv(name)
		if !found {
			return nil, fmt.Errorf("missing environment variable %s", name)
		}
		if value != "" && !slices.Contains(s.secrets, value) {
			s.secrets = append(s.secrets, value)
		}
		return value, nil
	}
	if name, ok := strings.CutSuffix(ref, "()"); ok {
		switch name {
		case "now":
			return s.Now().UTC().Format(time.RFC3339Nano), nil
		case "uuid":
			return s.UUID()
		}
		if !identifier.MatchString(name) {
			return nil, errors.New("invalid template function")
		}
		return s.call(name)
	}
	if ref == "" || strings.ContainsAny(ref, "${}()\r\n") {
		return nil, errors.New("invalid placeholder")
	}
	return s.Resolve(ref)
}

func (s *Scenario) call(name string) (result any, err error) {
	fn := s.functions[name]
	if fn == nil {
		return nil, fmt.Errorf("unknown template function %q", name)
	}
	if s.active[name] {
		return nil, fmt.Errorf("cyclic template function %q", name)
	}
	if s.active == nil {
		s.active = map[string]bool{}
	}
	s.active[name] = true
	defer delete(s.active, name)
	defer recoverError(&err)
	value, err := fn(s)
	if err != nil {
		return nil, fmt.Errorf("template function %s: %w", name, err)
	}
	return copyValue(value, 0)
}

// Match configuration and runtime values together. Masking a shorter prefix
// first could leave the rest of a credential visible.
func (s *Scenario) protect(err error) error {
	if err == nil {
		return nil
	}
	return redact.New(s.secrets).Error(err)
}
