package redis_test

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
	"github.com/stepport/stepport-go/redis"
)

func TestRedisCatalogue(t *testing.T) {
	data, err := os.ReadFile("../../spec/redis.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Step      stepport.Step
		StepCases []struct{ Text, Expected string }
	}
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	if len(spec.StepCases) == 0 {
		t.Fatal("missing Redis step matching cases")
	}

	s := stepport.New()
	s.Use(httpclient.New(), httpmock.New())
	if _, err := s.Match(spec.Step.Example); !errors.Is(err, stepport.ErrUndefined) {
		t.Fatal("the HTTP catalogue must exclude the Redis step")
	}
	s.Use(redis.New(redis.Config{
		Name: "paymentReplay", Addr: "127.0.0.1:6379", Password: "synthetic",
		RunID: "22222222-2222-4222-8222-222222222222", BeforeCreate: time.Unix(1700000000, 0),
	}))
	got, err := s.Match(spec.Step.Example)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != spec.Step.ID || got.Pattern != spec.Step.Pattern || got.Example != spec.Step.Example {
		t.Fatal("registered Redis step differs from the portable grammar")
	}
	for _, tc := range spec.StepCases {
		step, err := s.Match(tc.Text)
		if errors.Is(err, stepport.ErrUndefined) {
			step.ID = "undefined"
		} else if err != nil {
			t.Fatal(err)
		}
		if step.ID != tc.Expected {
			t.Errorf("%q: expected %s, got %s", tc.Text, tc.Expected, step.ID)
		}
	}

	features, err := godog.TestSuite{
		Options: &godog.Options{Paths: []string{"features"}, Tags: "@P31 && @needs-redis && ~@expected-failure"},
	}.RetrieveFeatures()
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, feature := range features {
		for _, scenario := range feature.Pickles {
			for _, step := range scenario.Steps {
				matched, err := s.Match(step.Text)
				if err != nil {
					t.Fatal(err)
				}
				if matched.ID == got.ID && step.Text != got.Example {
					t.Fatal("P31 must use the registered Redis example verbatim")
				}
				if matched.ID == "httpclient.sendFile" || matched.ID == got.ID {
					order = append(order, matched.ID)
				}
			}
		}
	}
	if !slices.Equal(order, []string{"httpclient.sendFile", got.ID, "httpclient.sendFile", got.ID}) {
		t.Fatal("P31 must read the Redis record after creation and again after replay")
	}
}
