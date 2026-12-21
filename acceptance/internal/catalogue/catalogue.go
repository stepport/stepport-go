// Package catalogue checks opt-in registrations without executing their handlers.
package catalogue

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
	"github.com/stepport/stepport-go/internal/cataloguetest"
)

// CheckPayment verifies every published example. Only the storage suites pass
// a replay tag (P30 or P31) to require the original creation and replay order.
func CheckPayment(t *testing.T, ext stepport.Extension, tag string) {
	t.Helper()
	owner := ext.Name()
	c := load(t, "../../spec/"+owner+".json")
	s := stepport.New()
	s.Use(httpclient.New(), httpmock.New())
	for _, f := range c.Forms() {
		if _, err := s.Match(f.Example); !errors.Is(err, stepport.ErrUndefined) {
			t.Fatalf("HTTP alone must exclude %s: %v", f.ID, err)
		}
	}
	s.Use(ext)
	scenarios := loadScenarios(t, "features")
	if err := check(s, owner, c, scenarios); err != nil {
		t.Fatal(err)
	}
	if tag != "" {
		if err := checkReplay(s, c.Step, scenarios, tag); err != nil {
			t.Fatal(err)
		}
	}
}

func load(t *testing.T, path string) cataloguetest.Contract {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var c cataloguetest.Contract
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func loadScenarios(t *testing.T, path string) []*godog.Scenario {
	t.Helper()
	features, err := godog.TestSuite{Options: &godog.Options{Paths: []string{path}}}.RetrieveFeatures()
	if err != nil {
		t.Fatal(err)
	}
	var scenarios []*godog.Scenario
	for _, feature := range features {
		scenarios = append(scenarios, feature.Pickles...)
	}
	return scenarios
}

func check(s *stepport.Suite, owner string, c cataloguetest.Contract, scenarios []*godog.Scenario) error {
	if err := c.Validate(owner); err != nil {
		return err
	}
	registered, err := s.Catalogue()
	if err != nil {
		return err
	}
	ordered := c.Forms()
	forms := make(map[string]cataloguetest.Form, len(ordered))
	for _, got := range registered {
		if got.Owner != owner {
			continue
		}
		if len(forms) >= len(ordered) || got.ID != ordered[len(forms)].ID {
			return fmt.Errorf("%s: registration order differs from the portable grammar", got.ID)
		}
		f := ordered[len(forms)]
		if got.Pattern != f.Pattern || got.Example != f.Example {
			return fmt.Errorf("%s: registration differs from the portable grammar", got.ID)
		}
		forms[f.ID] = f
	}
	if len(forms) != len(ordered) {
		return fmt.Errorf("%s: expected %d registrations, got %d", owner, len(ordered), len(forms))
	}
	for _, tc := range c.StepCases {
		got, err := s.Match(tc.Text)
		if errors.Is(err, stepport.ErrUndefined) {
			got.ID = "undefined"
		} else if err != nil {
			return err
		}
		if got.ID != tc.Expected {
			return fmt.Errorf("%q: expected %s, got %s", tc.Text, tc.Expected, got.ID)
		}
	}

	covered := make(map[string]bool)
	for _, scenario := range scenarios {
		var needs []string
		passing := true
		for _, tag := range scenario.Tags {
			if strings.HasPrefix(tag.Name, "@needs-") {
				needs = append(needs, tag.Name)
			}
			if tag.Name == "@expected-failure" {
				passing = false
			}
		}
		if len(needs) != 1 || needs[0] != "@needs-"+owner {
			return fmt.Errorf("%s requires @needs-%s as its only prerequisite", scenario.Name, owner)
		}
		for _, step := range scenario.Steps {
			got, err := s.Match(step.Text)
			if err != nil {
				return fmt.Errorf("%s: %w", scenario.Name, err)
			}
			f, ok := forms[got.ID]
			if !ok {
				continue
			}
			exact, err := f.ExampleMatch(step)
			if err != nil {
				return fmt.Errorf("%s: %w", scenario.Name, err)
			}
			if passing && exact {
				covered[f.ID] = true
			}
		}
	}
	for _, f := range ordered {
		if !covered[f.ID] {
			return fmt.Errorf("%s: no passing scenario uses the complete example", f.ID)
		}
	}
	return nil
}

func checkReplay(s *stepport.Suite, form cataloguetest.Form, scenarios []*godog.Scenario, replayTag string) error {
	var order []string
	for _, scenario := range scenarios {
		var replay, failure bool
		for _, tag := range scenario.Tags {
			replay = replay || tag.Name == replayTag
			failure = failure || tag.Name == "@expected-failure"
		}
		if !replay || failure {
			continue
		}
		for _, step := range scenario.Steps {
			got, err := s.Match(step.Text)
			if err != nil {
				return err
			}
			if got.ID == form.ID && step.Text != form.Example {
				return fmt.Errorf("%s must use the original %s example", replayTag, got.ID)
			}
			if got.ID == "httpclient.sendFile" || got.ID == form.ID {
				order = append(order, got.ID)
			}
		}
	}
	if !slices.Equal(order, []string{"httpclient.sendFile", form.ID, "httpclient.sendFile", form.ID}) {
		return fmt.Errorf("%s must check %s after creation and again after replay", replayTag, form.ID)
	}
	return nil
}
