package postgresql_test

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
	"github.com/stepport/stepport-go/postgresql"
)

// Scope only by customer so a second payment with another ID remains visible.
func paymentQuery() postgresql.Query {
	return postgresql.Query{
		Name: "paymentByCustomer",
		SQL: `SELECT id, customer_id AS "customerId", amount, currency, status
FROM playground.payment_creations
WHERE customer_id = $1
LIMIT 2`,
		Bindings: []postgresql.Type{postgresql.UUID},
		Columns: map[string]postgresql.Type{
			"id": postgresql.UUID, "customerId": postgresql.UUID,
			"amount": postgresql.BigInt, "currency": postgresql.Text, "status": postgresql.Text,
		},
	}
}

func TestPostgreSQLCatalogue(t *testing.T) {
	data, err := os.ReadFile("../../spec/postgresql.json")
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
		t.Fatal("missing PostgreSQL step matching cases")
	}
	s := stepport.New()
	s.Use(httpclient.New(), httpmock.New())
	if _, err := s.Match(spec.Step.Example); !errors.Is(err, stepport.ErrUndefined) {
		t.Fatal("the HTTP catalogue must exclude the PostgreSQL step")
	}
	s.Use(postgresql.New("postgres://reader:synthetic@localhost/payments", paymentQuery()))
	got, err := s.Match(spec.Step.Example)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != spec.Step.ID || got.Pattern != spec.Step.Pattern || got.Example != spec.Step.Example {
		t.Fatal("registered PostgreSQL step differs from the portable grammar")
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
		Options: &godog.Options{Paths: []string{"features"}, Tags: "@P30 && @needs-postgresql && ~@expected-failure"},
	}.RetrieveFeatures()
	if err != nil {
		t.Fatal(err)
	}
	sends, reads := 0, 0
	for _, feature := range features {
		for _, scenario := range feature.Pickles {
			for _, step := range scenario.Steps {
				matched, err := s.Match(step.Text)
				if err != nil {
					t.Fatal(err)
				}
				if matched.ID == "httpclient.sendFile" {
					sends++
				}
				if step.Text == got.Example {
					reads++
					if reads != sends {
						t.Fatal("P30 must check the row after each request")
					}
				}
			}
		}
	}
	if reads != 2 || sends != 2 {
		t.Errorf("P30 should exercise creation and replay, got %d requests and %d reads", sends, reads)
	}
}
