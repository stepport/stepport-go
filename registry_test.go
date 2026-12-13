package stepport

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func sample(name, pattern, example string) Extension {
	return extension{name, func(r *Registry) error {
		r.Step(Step{ID: name + ".pay", Pattern: pattern, Usage: "Pay an invoice.", Example: example},
			func(context.Context, Arguments) error { return nil })
		return nil
	}}
}

func TestValidationAndCatalogue(t *testing.T) {
	pay := sample("billing", "I pay {int}", "I pay 10")
	for _, tc := range []struct {
		extra Extension
		want  string
	}{
		{pay, "duplicate or reserved"},
		{sample("context", "I remember", "I remember"), "reserved"},
		{sample("other", "I pay {int}", "I pay 2"), "duplicate step"},
		{sample("other", "I owe {float}", "I owe 1.5"), "expected {string}"},
		{sample("other", "I owe {int}", "I owe nothing"), "example"},
		{nil, "nil extension"},
	} {
		s := New()
		s.Use(pay, tc.extra)
		if err := s.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("want %s, got %v", tc.want, err)
		}
	}
	s := New()
	s.Use(pay)
	steps, err := s.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || steps[0].ID != "context.uuid" || steps[1].Owner != "billing" || !strings.Contains(steps[1].Source, "registry_test.go:") {
		t.Fatalf("unexpected catalogue: %+v", steps)
	}
	steps[1].ID = "changed"
	again, err := s.Catalogue()
	if err != nil || again[1].ID != "billing.pay" {
		t.Fatalf("mutated catalogue: %v %v", again, err)
	}
}

func TestPreflight(t *testing.T) {
	for _, tc := range []struct {
		step      string
		kind      error
		fragments []string
	}{
		{"I pay 30", ErrAmbiguous, []string{"billing.pay", "fixed.pay", "registry_test.go:"}},
		{"I owe 30", ErrUndefined, []string{"I owe 30"}},
	} {
		s := New(feature(t, "Scenario: first\n  When I pay 10\nScenario: second\n  When "+tc.step))
		s.Use(sample("billing", "I pay {int}", "I pay 10"), sample("fixed", "I pay 30", "I pay 30"),
			extension{"guard", func(r *Registry) error {
				r.Before(func(ctx context.Context) (context.Context, error) { t.Error("unexpected setup"); return ctx, nil })
				return nil
			}})
		err := s.run(t.Context())
		if !errors.Is(err, tc.kind) {
			t.Fatalf("expected %v, got %v", tc.kind, err)
		}
		for _, piece := range append(tc.fragments, "sample.feature:5") {
			if !strings.Contains(err.Error(), piece) {
				t.Errorf("missing %q in %v", piece, err)
			}
		}
	}
}

func TestRegistrationErrorIsSafe(t *testing.T) {
	path := tempFile(t, "stepport.yaml", "billing:\n  token: test-sentinel\n")
	s := New(WithConfig(path))
	s.Use(extension{"billing", func(r *Registry) error {
		var cfg struct{ Token string }
		if err := r.Config(&cfg); err != nil {
			return err
		}
		return fmt.Errorf("invalid token %s", cfg.Token)
	}})
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "invalid token [REDACTED]") {
		t.Fatal("expected redacted configuration failure")
	}
}

func TestRegistrationPanicNeverPublishesPartialPlan(t *testing.T) {
	s := New()
	s.Use(extension{"broken", func(r *Registry) error {
		panic("setup panic")
	}})
	for range 2 {
		if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "setup panic") {
			t.Fatalf("expected registration failure, got %v", err)
		}
	}
}

func TestUnknownStepRedactsBeforeQuoting(t *testing.T) {
	_, err := New().Match(`request {"credentials":["SENTINEL"]}`)
	if !errors.Is(err, ErrUndefined) || strings.Contains(err.Error(), "SENTINEL") {
		t.Fatal("an unknown step must not disclose credentials")
	}
}
