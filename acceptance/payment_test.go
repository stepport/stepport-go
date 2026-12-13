package acceptance_test

import (
	"encoding/json"
	"fmt"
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

type paymentURL struct{ name, override string }

func paymentURLs() []paymentURL {
	return []paymentURL{
		{"APP_URL", "STEPPORT_HTTPCLIENT__BASEURL"},
		{"CUSTOMER_URL", "STEPPORT_HTTPMOCK__PROVIDERS__CUSTOMER__URL"},
		{"BANK_URL", "STEPPORT_HTTPMOCK__PROVIDERS__BANK__URL"},
		{"NOTIFICATION_URL", "STEPPORT_HTTPMOCK__PROVIDERS__NOTIFICATION__URL"},
	}
}

// StepPort and the independent checks must contact the same services.
func checkPaymentURLs(notifications bool) error {
	for _, target := range paymentURLs() {
		if target.name == "NOTIFICATION_URL" && !notifications {
			continue
		}
		if value, set := os.LookupEnv(target.override); set && (value == "" || value != os.Getenv(target.name)) {
			return fmt.Errorf("unset %s or match the nonempty value of %s", target.override, target.name)
		}
	}
	return nil
}

func externalSuite(t *testing.T, path string) *stepport.Suite {
	t.Helper()
	if err := checkPaymentURLs(path == "notifications.yaml"); err != nil {
		t.Fatal(err)
	}
	suite := configuredSuite(path)
	if err := suite.Validate(); err != nil {
		t.Fatal(err)
	}
	return suite
}

func localPaymentURLs(t *testing.T, base string) {
	t.Helper()
	for _, target := range paymentURLs() {
		t.Setenv(target.name, base)
		if _, set := os.LookupEnv(target.override); set {
			t.Setenv(target.override, base)
		}
	}
}

func TestPaymentURLOverrides(t *testing.T) {
	const base = "http://example.test"
	for _, target := range paymentURLs() {
		t.Setenv(target.name, base)
		t.Setenv(target.override, base)
	}
	t.Setenv("STEPPORT_HTTPCLIENT__TIMEOUT", "1s")
	if err := checkPaymentURLs(true); err != nil {
		t.Fatal(err)
	}
	for _, target := range paymentURLs() {
		t.Run(target.name, func(t *testing.T) {
			want := "unset " + target.override + " or match the nonempty value of " + target.name
			for _, value := range []string{"http://unrelated.test", ""} {
				t.Setenv(target.override, value)
				if value == "" {
					t.Setenv(target.name, "")
				}
				if err := checkPaymentURLs(true); err == nil || err.Error() != want {
					t.Fatal("expected a conflict naming both variables without their values")
				}
				if target.name == "NOTIFICATION_URL" {
					if err := checkPaymentURLs(false); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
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
	localPaymentURLs(t, "http://example.test")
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
