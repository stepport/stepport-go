package cataloguetest

import (
	"testing"
	"testing/fstest"

	"github.com/cucumber/godog"
)

func TestPaymentTag(t *testing.T) {
	for _, tc := range []struct {
		tags, want string
		invalid    bool
	}{
		{"", "", false},
		{"@P01", "@P01", false},
		{"@P99", "@P99", false},
		{"@P100", "@P100", false},
		{"@Priority @P100", "@P100", false},
		{"@P1000", "@P1000", false},
		{"@P00", "", true},
		{"@P1", "", true},
		{"@P0100", "", true},
		{"@P100x", "", true},
		{"@P99 @P100", "", true},
		{"@P100 @P001", "", true},
	} {
		text := "@needs-sample " + tc.tags + "\nFeature: Tags\n  Scenario: Read ID\n    Given sample 1\n"
		features, err := godog.TestSuite{Options: &godog.Options{
			FS:    fstest.MapFS{"tags.feature": {Data: []byte(text)}},
			Paths: []string{"tags.feature"},
		}}.RetrieveFeatures()
		if err != nil {
			t.Fatal(err)
		}
		if len(features) != 1 || len(features[0].Pickles) != 1 {
			t.Fatalf("expected one scenario for tags %q", tc.tags)
		}
		got, err := PaymentTag(features[0].Pickles[0])
		if got != tc.want || (err != nil) != tc.invalid {
			t.Errorf("tags %q: got %q, %v", tc.tags, got, err)
		}
	}
}
