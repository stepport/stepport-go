package acceptance_test

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
)

func paymentSuite() *stepport.Suite {
	return configuredSuite("stepport.yaml")
}

func configuredSuite(path string) *stepport.Suite {
	suite := stepport.New(stepport.WithConfig(path))
	suite.Use(httpclient.New(), httpmock.New())
	return suite
}

// The Compose runner compares these subtests with completed scenario tests.
// Derive the expected stage from inherited tags, independently of Go's -run filter.
func TestPaymentInventory(t *testing.T) {
	features, err := godog.TestSuite{Options: &godog.Options{Paths: []string{"features"}}}.RetrieveFeatures()
	if err != nil {
		t.Fatal(err)
	}
	id := regexp.MustCompile(`^@P[0-9]{2}$`)
	seen := make(map[string]string)
	for _, feature := range features {
		for _, scenario := range feature.Pickles {
			stage, tag := "base", ""
			for _, candidate := range scenario.Tags {
				if candidate.Name == "@needs-notifications" {
					stage = "notifications"
				}
				if id.MatchString(candidate.Name) {
					if tag != "" {
						t.Fatalf("%q has multiple @Pnn tags", scenario.Name)
					}
					tag = candidate.Name
				}
			}
			if tag == "" {
				t.Fatalf("%q has no @Pnn tag", scenario.Name)
			}
			t.Run(stage+"/"+tag, func(t *testing.T) {
				if other, ok := seen[tag]; ok {
					t.Errorf("%s identifies both %q and %q", tag, other, scenario.Name)
				}
				seen[tag] = scenario.Name
			})
		}
	}
}

// Check the real catalogue and configuration without starting any services.
func TestPaymentCatalogue(t *testing.T) {
	for _, name := range []string{"APP_URL", "BANK_URL", "CUSTOMER_URL", "NOTIFICATION_URL"} {
		t.Setenv(name, "http://example.test")
	}
	t.Setenv("PLAYGROUND_TOKEN", "synthetic")
	if err := configuredSuite("notifications.yaml").Validate(); err != nil {
		t.Fatal(err)
	}
	steps, err := paymentSuite().Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../spec/steps.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec []stepport.Step
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	if len(steps) != len(spec) {
		t.Fatalf("catalogue contains %d steps, expected %d from spec/steps.json", len(steps), len(spec))
	}
	expected := make(map[string]string)
	for _, s := range spec {
		expected[s.ID] = s.Pattern
	}
	for _, s := range steps {
		if expected[s.ID] != s.Pattern {
			t.Errorf("%s: pattern differs from spec/steps.json", s.ID)
		}
	}
}
