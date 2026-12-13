package acceptance_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
)

func paymentSuite() *stepport.Suite {
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(httpclient.New(), httpmock.New())
	return suite
}

// Check the real catalogue and configuration without starting any services.
func TestPaymentCatalogue(t *testing.T) {
	for _, name := range []string{"APP_URL", "BANK_URL", "CUSTOMER_URL"} {
		t.Setenv(name, "http://example.test")
	}
	t.Setenv("PLAYGROUND_TOKEN", "synthetic")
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
