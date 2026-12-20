package storage

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

// Exercise the scenario boundary without a reader or a provider dependency.
type observations struct{}

func (observations) Name() string { return "observations" }

func (observations) Register(r *stepport.Registry) error {
	Register(r, "redis")
	Register(r, "postgresql")
	return nil
}

func TestStorageCaptures(t *testing.T) {
	file, err := os.Open("../../spec/storage-captures.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	var cases []struct {
		Provider, Path                  string
		Snapshot, Expected              any
		ChangedBinding, NewRead, Reject bool
	}
	d := json.NewDecoder(file)
	d.UseNumber()
	d.DisallowUnknownFields()
	if err := d.Decode(&cases); err != nil || len(cases) == 0 || d.Decode(new(any)) != io.EOF {
		t.Fatal("expected storage capture cases")
	}

	suite := stepport.New()
	suite.Use(observations{})
	var after context.Context
	run := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			suite.Register(sc)
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				after = ctx
				state, _ := stepport.FromContext(ctx)
				for i, tc := range cases {
					Clear(ctx, tc.Provider)
					if err := state.Set("saved", "original"); err != nil {
						return ctx, err
					}
					binding := ""
					if tc.Provider == "redis" {
						binding = "reportId:job-A"
					}
					if err := Save(ctx, tc.Provider, "result", binding, tc.Snapshot); err != nil {
						return ctx, err
					}
					if tc.NewRead {
						Clear(ctx, tc.Provider)
					}
					if tc.ChangedBinding {
						binding = "reportId:job-B"
					}
					err := Capture(ctx, tc.Provider, "result", binding, tc.Path, "saved")
					got, found := state.Get("saved")
					want := tc.Expected
					if tc.Reject {
						want = "original"
					}
					if (err != nil) != tc.Reject || !found || !reflect.DeepEqual(got, want) {
						t.Errorf("case %d: wrong capture or destination", i)
					}
				}
				if err := Save(ctx, "redis", "last", "", "verified"); err != nil {
					return ctx, err
				}
				Clear(ctx, "postgresql")
				return ctx, Capture(ctx, "redis", "last", "", "$", "saved")
			})
		},
		Options: &godog.Options{
			Strict: true, Output: io.Discard, Format: "progress",
			FeatureContents: []godog.Feature{{
				Name: "captures.feature", Contents: []byte("Feature: Captures\n  Scenario: Check boundaries\n    Given I generate a UUID as \"id\"\n"),
			}},
		},
	}
	if run.Run() != 0 || after == nil || Capture(after, "redis", "last", "", "$", "saved") == nil {
		t.Fatal("expected one successful scenario and an expired snapshot")
	}
}
