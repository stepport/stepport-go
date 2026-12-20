//go:build acceptance

package postgresql_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
	"github.com/stepport/stepport-go/postgresql"
)

func TestPostgreSQLHistory(t *testing.T) {
	db, reader, unrelated := openFixture(t)
	for _, tc := range []struct {
		name, fixture, failure string
	}{
		{"P82", "", ""},
		{"P83", "", ""},
		{"missing", "history", "missing rows"},
		{"extra", "history", "extra rows"},
		{"swapped", "history", "mismatch at row 1 column amount"},
		{"altered", "history", "mismatch at row 2 column status"},
		{"lostMultiplicity", "details", "mismatch at row 2"},
		{"null", "first", "invalid value at row 1 column amount"},
		{"wrongType", "first", "invalid columns"},
		{"emptyType", "empty", "invalid columns"},
		{"denied", "empty", "unavailable"},
		{"interrupted", "first", "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			c := historyCase{
				observation: observation{db: db, outcome: tc.name},
				reader:      reader,
				result:      paymentHistory(),
			}
			if tc.fixture == "details" || tc.name == "P83" {
				c.result = paymentDetails()
			}
			c.configure(t, ctx)
			c.run(t, ctx, tc.fixture, tc.failure)
			c.checkIsolation(t, unrelated)
		})
	}
}

type historyCase struct {
	observation
	reader, approved, declined string
	result                     postgresql.Result
	reads                      int
}

func (c *historyCase) run(t *testing.T, ctx context.Context, fixture, want string) {
	t.Helper()
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(httpclient.New(), httpmock.New(), postgresql.NewResults(postgresql.Reader{URL: c.reader}, c.result))
	if suite.Validate() != nil {
		t.Fatal("invalid PostgreSQL result suite")
	}
	var output bytes.Buffer
	options := &godog.Options{
		Format: "progress", Output: &output, NoColors: true, DefaultContext: ctx, Strict: true, Concurrency: 1,
	}
	if want == "" {
		options.Paths, options.Tags = []string{"features/history.feature"}, "@"+c.outcome
	} else {
		feature := fmt.Sprintf(`Feature: Observe controlled rows
  Scenario: Reject incorrect or incomplete results
    Given I generate a UUID as "customerId"
    Then the PostgreSQL query "%s" should return rows using "postgresql/%s.json"
`, c.result.Name, fixture)
		options.FeatureContents = []godog.Feature{{Name: "control.feature", Contents: []byte(feature)}}
	}
	var runs int
	var failure error
	runner := godog.TestSuite{
		Name: "postgresql-history", Options: options,
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			suite.Register(sc)
			sc.StepContext().After(c.afterStep)
			sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
				runs++
				failure = err
				if want == "" {
					requests, reads := 5, 5
					if c.outcome == "P83" {
						requests, reads = 0, 1
					}
					if len(httpclient.History(ctx)) != requests || c.reads != reads {
						return ctx, errors.New("unexpected HTTP or PostgreSQL observation count")
					}
				}
				return ctx, nil
			})
		},
	}
	status := runner.Run()
	if runs != 1 {
		t.Errorf("expected one scenario, got %d", runs)
	}
	for _, private := range []string{
		c.customer, c.approved, c.declined, c.reader, os.Getenv("POSTGRES_ADMIN_URL"), os.Getenv("PLAYGROUND_TOKEN"),
		"customer's note", "playground.payment_creations", "division by zero", "permission denied", "SQLSTATE",
	} {
		if private != "" && strings.Contains(output.String(), private) {
			t.Fatal("PostgreSQL diagnostics exposed private data")
		}
	}
	if want == "" {
		if status != 0 || failure != nil {
			t.Errorf("payment history or independent verification failed after %d observations", c.reads)
		}
		return
	}
	message := "postgresql.rows: " + c.result.Name + ": " + want
	if status == 0 || failure == nil || failure.Error() != message || !strings.Contains(output.String(), message) {
		t.Errorf("expected %s", message)
	}
}

func (c *historyCase) afterStep(ctx context.Context, step *godog.Step, status godog.StepResultStatus, _ error) (context.Context, error) {
	if status != godog.StepPassed {
		return ctx, nil
	}
	s, _ := stepport.FromContext(ctx)
	if step.Text == `I generate a UUID as "customerId"` {
		if err := c.reserve(ctx, s); err != nil {
			return ctx, err
		}
		return ctx, c.seed(ctx, s)
	}
	if !strings.HasPrefix(step.Text, "the PostgreSQL query ") {
		return ctx, nil
	}
	c.reads++
	if c.outcome == "P82" {
		return ctx, c.verify(ctx, s)
	}
	return ctx, nil
}

// Observe all creations through a separate connection after each assertion.
// Only the two original 201 responses can supply the payment IDs.
func (c *historyCase) verify(ctx context.Context, state *stepport.Scenario) error {
	history := httpclient.History(ctx)
	statuses := []int{400, 201, 201, 201, 409}
	if len(history) != c.reads || c.reads > len(statuses) {
		return errors.New("expected a read after each request")
	}
	last := history[c.reads-1]
	if last.Method != "POST" || last.Endpoint != "create-payment" || last.Status != statuses[c.reads-1] {
		return errors.New("unexpected HTTP exchange")
	}
	if c.reads == 2 {
		id, _ := state.Get("paymentId")
		c.approved, _ = id.(string)
		if uuid.Validate(c.approved) != nil {
			return errors.New("expected an original payment ID")
		}
	}
	if c.reads == 3 {
		id, _ := state.Get("declinedId")
		c.declined, _ = id.(string)
		if uuid.Validate(c.declined) != nil || c.approved == c.declined {
			return errors.New("expected a distinct second payment ID")
		}
	}
	count := min(c.reads-1, 2)
	var total, approved, declined int
	err := c.db.QueryRow(ctx, `SELECT count(*),
		count(*) FILTER (WHERE id::text=$2 AND amount=1250 AND currency='BRL' AND status='AUTHORIZED'),
		count(*) FILTER (WHERE id::text=$3 AND amount=9999 AND currency='BRL' AND status='DECLINED')
		FROM playground.payment_creations WHERE customer_id=$1`, c.customer, c.approved, c.declined).
		Scan(&total, &approved, &declined)
	if err != nil || total != count || approved != min(count, 1) || approved+declined != total {
		return errors.New("unexpected payment creations")
	}
	amounts := []int64{1250, 9999}
	return c.checkCalls(ctx, amounts[:count]...)
}

// Change one property at a time. The feature and fixtures never contain SQL.
func (c *historyCase) configure(t *testing.T, ctx context.Context) {
	t.Helper()
	q := &c.result.Query
	switch c.outcome {
	case "swapped":
		q.SQL = strings.Replace(q.SQL, "ORDER BY amount, id", "ORDER BY amount DESC, id", 1)
	case "lostMultiplicity":
		q.SQL = strings.Replace(q.SQL, "(true), (true), (false)", "(true), (false), (false)", 1)
	case "null":
		q.SQL = strings.Replace(q.SQL, ", amount,", ", NULL::bigint AS amount,", 1)
	case "wrongType", "emptyType":
		q.SQL = strings.Replace(q.SQL, ", amount,", ", amount::integer AS amount,", 1)
	case "denied":
		// Keep the application's own table and grants unchanged.
		if _, err := c.db.Exec(ctx, "CREATE TABLE playground.private_creations (LIKE playground.payment_creations)"); err != nil {
			t.Fatal("cannot prepare the permission control")
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if _, err := c.db.Exec(ctx, "DROP TABLE playground.private_creations"); err != nil {
				t.Error("cannot remove the permission control")
			}
		})
		q.SQL = strings.Replace(q.SQL, "playground.payment_creations", "playground.private_creations", 1)
	case "interrupted":
		// Emit the matching row before evaluating the failing expression.
		q.SQL = `SELECT id, customer_id AS "customerId", amount, currency, status
FROM playground.payment_creations WHERE customer_id = $1
UNION ALL
SELECT id, customer_id, amount / (amount - 1250), currency, status
FROM playground.payment_creations WHERE customer_id = $1`
	}
}

// All service actions remain in P82. Only the adverse controls seed rows.
func (c *historyCase) seed(ctx context.Context, state *stepport.Scenario) error {
	switch c.outcome {
	case "P82", "P83", "lostMultiplicity", "emptyType":
		return nil
	case "denied":
		return c.verifyFailure(ctx, 0, "42501")
	}
	c.approved, c.declined = uuid.NewString(), uuid.NewString()
	if state.Set("paymentId", c.approved) != nil || state.Set("declinedId", c.declined) != nil {
		return errors.New("cannot set control payment IDs")
	}
	_, err := c.db.Exec(ctx, `INSERT INTO playground.payment_creations
		VALUES ($1, $2, 1250, 'BRL', 'AUTHORIZED')`, c.approved, c.customer)
	if err != nil {
		return errors.New("cannot seed the first payment")
	}
	switch c.outcome {
	case "interrupted":
		return c.verifyFailure(ctx, 1, "22012")
	case "extra", "swapped", "altered":
		status := "DECLINED"
		if c.outcome == "altered" {
			status = "AUTHORIZED"
		}
		_, err = c.db.Exec(ctx, `INSERT INTO playground.payment_creations
			VALUES ($1, $2, 9999, 'BRL', $3)`, c.declined, c.customer, status)
		if err == nil && c.outcome == "extra" {
			_, err = c.db.Exec(ctx, `INSERT INTO playground.payment_creations
				VALUES (gen_random_uuid(), $1, 10000, 'BRL', 'DECLINED')`, c.customer)
		}
		if err != nil {
			return errors.New("cannot seed the remaining payments")
		}
	}
	return nil
}

// Independently require the specific server error and the number of rows
// delivered before it. A connection failure cannot satisfy these controls.
func (c *historyCase) verifyFailure(ctx context.Context, prefix int, code string) (err error) {
	reader, err := pgx.Connect(ctx, c.reader)
	if err != nil {
		return errors.New("cannot open the control reader")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if reader.Close(cleanup) != nil {
			err = errors.Join(err, errors.New("cannot close the control reader"))
		}
	}()
	count := 0
	rows, err := reader.Query(ctx, c.result.SQL, c.customer)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			count++
		}
		err = rows.Err()
	}
	var server *pgconn.PgError
	if count != prefix || !errors.As(err, &server) || server.Code != code {
		return errors.New("expected a controlled PostgreSQL failure")
	}
	return nil
}
