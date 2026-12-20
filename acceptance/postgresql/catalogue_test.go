package postgresql_test

import (
	"testing"

	"github.com/stepport/stepport-go/acceptance/internal/catalogue"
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
	catalogue.CheckPayment(t, postgresql.New("postgres://reader:synthetic@localhost/payments", paymentQuery()), "@P30")
}
