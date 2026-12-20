// Package catalogue checks opt-in registrations without executing their handlers.
package catalogue

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
	"github.com/stepport/stepport-go/internal/cataloguetest"
)

// CheckPayment verifies every published example and keeps the original replay
// invariant specific to P30 or P31. Later scenarios can use any registered form.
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
	if err := check(s, owner, c, "features", tag); err != nil {
		t.Fatal(err)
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

func check(s *stepport.Suite, owner string, c cataloguetest.Contract, path, replayTag string) error {
	if err := c.Validate(owner); err != nil {
		return err
	}
	registered, err := s.Catalogue()
	if err != nil {
		return err
	}
	forms := make(map[string]cataloguetest.Form)
	for _, f := range c.Forms() {
		forms[f.ID] = f
	}
	count := 0
	for _, got := range registered {
		if got.Owner != owner {
			continue
		}
		count++
		f, ok := forms[got.ID]
		if !ok || got.Pattern != f.Pattern || got.Example != f.Example {
			return fmt.Errorf("%s: registration differs from the portable grammar", got.ID)
		}
	}
	if count != len(forms) {
		return fmt.Errorf("%s: expected %d registrations, got %d", owner, len(forms), count)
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

	features, err := godog.TestSuite{Options: &godog.Options{Paths: []string{path}}}.RetrieveFeatures()
	if err != nil {
		return err
	}
	covered := make(map[string]bool)
	var order []string
	for _, feature := range features {
		for _, scenario := range feature.Pickles {
			tags := make(map[string]bool)
			for _, tag := range scenario.Tags {
				tags[tag.Name] = true
			}
			passing := !tags["@expected-failure"]
			replay := passing && tags[replayTag] && tags["@needs-"+owner]
			for _, step := range scenario.Steps {
				got, err := s.Match(step.Text)
				if err != nil {
					return fmt.Errorf("%s: %w", scenario.Name, err)
				}
				if replay && (got.ID == "httpclient.sendFile" || got.ID == c.Step.ID) {
					if got.ID == c.Step.ID && step.Text != c.Step.Example {
						return fmt.Errorf("%s must use the original %s example", replayTag, got.ID)
					}
					order = append(order, got.ID)
				}
				f, ok := forms[got.ID]
				if !ok {
					continue
				}
				if !tags["@needs-"+owner] {
					return fmt.Errorf("%s: %s requires @needs-%s", scenario.Name, got.ID, owner)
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
	}
	if replayTag != "" && !slices.Equal(order, []string{"httpclient.sendFile", c.Step.ID, "httpclient.sendFile", c.Step.ID}) {
		return fmt.Errorf("%s must check %s after creation and again after replay", replayTag, c.Step.ID)
	}
	for _, f := range c.Forms() {
		if !covered[f.ID] {
			return fmt.Errorf("%s: no passing scenario uses the complete example", f.ID)
		}
	}
	return nil
}
