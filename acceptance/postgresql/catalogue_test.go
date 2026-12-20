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

func paymentHistory() postgresql.Result {
	return postgresql.Result{
		Query: postgresql.Query{
			Name: "paymentHistory",
			SQL: `SELECT id, customer_id AS "customerId", amount, currency, status
FROM playground.payment_creations
WHERE customer_id = $1
ORDER BY amount, id`,
			Bindings: []postgresql.Type{postgresql.UUID},
			Columns:  paymentQuery().Columns,
		},
		MaxRows: 10, MaxBytes: 4096,
	}
}

// Controlled values exercise the driver without adding columns to Playground.
// Two rows are identical. The fixture lists them first, opposite the SQL order.
func paymentDetails() postgresql.Result {
	return postgresql.Result{
		Query: postgresql.Query{
			Name: "paymentDetails",
			SQL: `SELECT approved, 9007199254740993.2500::numeric AS gross,
    DATE '2024-02-29' AS posted, TIMESTAMPTZ '2024-02-29 23:59:59.123456+00' AS processed,
    json_build_object('customer', $1::uuid, 'cents', $2::bigint) AS payload,
    CASE WHEN approved THEN 'null'::jsonb END AS proof,
    CASE WHEN NOT approved THEN $3::text END AS note
FROM (VALUES (true), (true), (false)) AS decisions(approved)
ORDER BY approved`,
			Bindings: []postgresql.Type{postgresql.UUID, postgresql.BigInt, postgresql.Text},
			Columns: map[string]postgresql.Type{
				"approved": postgresql.Boolean, "gross": postgresql.Numeric,
				"posted": postgresql.Date, "processed": postgresql.TimestampTZ,
				"payload": postgresql.JSON, "proof": postgresql.JSONB, "note": postgresql.Text,
			},
		},
		Nullable: []string{"proof", "note"}, MaxRows: 3, MaxBytes: 4096,
	}
}

func TestPostgreSQLCatalogue(t *testing.T) {
	catalogue.CheckPayment(t, postgresql.NewResults(postgresql.Reader{
		URL:     "postgres://reader:synthetic@localhost/payments",
		Queries: []postgresql.Query{paymentQuery()},
	}, paymentHistory(), paymentDetails()), "@P30")
}
