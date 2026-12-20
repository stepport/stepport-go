//go:build acceptance

package postgresql_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/jackc/pgx/v5"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
	"github.com/stepport/stepport-go/postgresql"
)

const waitRows = `the PostgreSQL query "paymentHistory" should return rows using "postgresql/first.json" within "3s"`

func TestPostgreSQLWait(t *testing.T) {
	db, reader, unrelated := openFixture(t)
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(httpclient.New(), httpmock.New(), postgresql.NewResults(postgresql.Reader{URL: reader}, paymentHistory()))
	if suite.Validate() != nil {
		t.Fatal("invalid PostgreSQL wait suite")
	}
	for _, name := range []string{"P85", "delayed", "timeout", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			c := waitCase{observation: observation{db: db, outcome: name}}
			c.run(t, ctx, suite)
			c.checkIsolation(t, unrelated)
		})
	}
}

type waitCase struct {
	observation
	payment string
	waits   int
	gated   bool
}

func (c *waitCase) run(t *testing.T, ctx context.Context, suite *stepport.Suite) {
	t.Helper()
	var output bytes.Buffer
	options := &godog.Options{
		Format: "progress", Output: &output, NoColors: true, DefaultContext: ctx, Strict: true, Concurrency: 1,
	}
	if c.outcome == "P85" {
		options.Paths, options.Tags = []string{"features/wait.feature"}, "@P85"
	} else {
		options.FeatureContents = []godog.Feature{{Name: "control.feature", Contents: []byte(`Feature: Controlled visibility
  Scenario: Wait for the fixture transaction
    Given I generate a UUID as "customerId"
    Then ` + waitRows + `
    And I save the PostgreSQL result "paymentHistory" field "$[0].id" as "storedPaymentId"
`)}}
	}
	var runs int
	var failure, evidence error
	runner := godog.TestSuite{
		Name: "postgresql-wait", Options: options,
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			// Check even the failure paths before the suite removes its own mocks.
			sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
				runs++
				failure = err
				check, stop := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
				defer stop()
				evidence = c.verify(check)
				return ctx, nil
			})
			suite.Register(sc)
			sc.StepContext().After(c.afterStep)
		},
	}
	status := runner.Run()
	if runs != 1 || c.waits != 1 || c.outcome != "P85" && !c.gated {
		t.Error("expected one scenario and one wait with the required visibility controls")
	}
	if evidence != nil {
		t.Error(evidence)
	}
	for _, secret := range []string{c.customer, c.payment, os.Getenv("POSTGRES_READER_URL"),
		os.Getenv("POSTGRES_ADMIN_URL"), os.Getenv("PLAYGROUND_TOKEN"), "playground.payment_creations"} {
		if secret != "" && strings.Contains(output.String(), secret) {
			t.Fatal("wait diagnostics exposed private data")
		}
	}
	switch c.outcome {
	case "timeout":
		if status == 0 || failure == nil || !strings.Contains(failure.Error(), "storage wait elapsed") ||
			!strings.Contains(failure.Error(), "within 3s") || !strings.Contains(failure.Error(), "checks)") ||
			!strings.HasSuffix(failure.Error(), "last difference: missing rows") {
			t.Error("expected a bounded wait failure with the last missing row difference")
		}
	case "cancelled":
		if status == 0 || failure == nil || failure.Error() != "postgresql.wait: paymentHistory: context canceled" {
			t.Error("expected caller cancellation during the PostgreSQL wait")
		}
	default:
		if status != 0 || failure != nil {
			t.Error("expected a verified creation and a successful capture")
		}
	}
}

func (c *waitCase) afterStep(ctx context.Context, step *godog.Step, status godog.StepResultStatus, _ error) (context.Context, error) {
	state, _ := stepport.FromContext(ctx)
	if step.Text == waitRows && (status == godog.StepPassed || status == godog.StepFailed) {
		c.waits++
		if _, set := state.Get("storedPaymentId"); set {
			return ctx, errors.New("wait wrote the capture destination")
		}
	}
	if status != godog.StepPassed {
		return ctx, nil
	}
	switch step.Text {
	case `I generate a UUID as "customerId"`:
		if err := c.reserve(ctx, state); err != nil {
			return ctx, err
		}
		if c.outcome != "P85" {
			return c.holdCreation(ctx, state)
		}
	case `I save the HTTP response field "$.id" as "paymentId"`:
		id, _ := state.Get("paymentId")
		c.payment, _ = id.(string)
		// The application must have committed before 201. The subsequent
		// bounded wait must never hide a late application commit.
		return ctx, c.checkCreation(ctx)
	}
	return ctx, nil
}

func (c *waitCase) verify(ctx context.Context) error {
	state, _ := stepport.FromContext(ctx)
	captured, ok := state.Get("storedPaymentId")
	history := httpclient.History(ctx)
	if c.outcome == "P85" {
		if len(history) != 2 || history[0].Method != "POST" || history[0].Endpoint != "create-payment" ||
			history[0].Status != 201 || history[1].Method != "GET" || history[1].Endpoint != "get-stored-payment" ||
			history[1].Status != 200 || c.payment == "" || captured != c.payment {
			return errors.New("expected one creation and one retrieval using the verified ID")
		}
		return c.checkCreation(ctx)
	}
	if len(history) != 0 || (c.outcome == "delayed" && captured != c.payment) || (c.outcome != "delayed" && ok) {
		return errors.New("unexpected request or capture in the visibility control")
	}
	return c.checkCalls(ctx)
}

// Only the independent fixture owns this transaction. The registered reader
// keeps its normal SELECT-only grant and opens a new connection per attempt.
func (c *waitCase) holdCreation(ctx context.Context, state *stepport.Scenario) (context.Context, error) {
	id, err := state.UUID()
	if err != nil || state.Set("paymentId", id) != nil {
		return ctx, errors.New("cannot prepare the control ID")
	}
	c.payment = id
	// Flush the fixture's own earlier scans before taking the baseline.
	if _, err := c.db.Exec(ctx, "SELECT pg_stat_force_next_flush()"); err != nil {
		return ctx, errors.New("cannot flush fixture statistics")
	}
	tx, err := c.db.Begin(ctx)
	if err != nil {
		return ctx, errors.New("cannot begin the fixture transaction")
	}
	var done chan error
	state.Cleanup(func(cleanup context.Context) error {
		var err error
		if done != nil {
			err = <-done
		}
		ctx, stop := context.WithTimeout(cleanup, 2*time.Second)
		defer stop()
		if rollback := tx.Rollback(ctx); rollback != nil && !errors.Is(rollback, pgx.ErrTxClosed) {
			return errors.New("cannot roll back the fixture transaction")
		}
		c.gated = done != nil && err == nil
		return err
	})
	if _, err := tx.Exec(ctx, "SET LOCAL stats_fetch_consistency = 'none'"); err != nil {
		return ctx, errors.New("cannot enable fresh scan counters")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO playground.payment_creations
		VALUES ($1, $2, 1250, 'BRL', 'AUTHORIZED')`, id, c.customer); err != nil {
		return ctx, errors.New("cannot hold the fixture creation")
	}
	start, err := creationScans(ctx, tx)
	if err != nil {
		return ctx, err
	}
	wait, cancel := context.WithCancel(ctx)
	state.Cleanup(func(context.Context) error { cancel(); return nil })
	done = make(chan error, 1)
	go func() {
		gate, stop := context.WithTimeout(ctx, 2*time.Second)
		defer stop()
		err := awaitScans(gate, tx, start)
		if err == nil {
			switch c.outcome {
			case "delayed":
				if tx.Commit(gate) != nil {
					err = errors.New("cannot release the fixture creation")
				}
			case "cancelled":
				cancel()
			}
		}
		done <- err
	}()
	return wait, nil
}

func creationScans(ctx context.Context, tx pgx.Tx) (int64, error) {
	var scans int64
	err := tx.QueryRow(ctx, `SELECT seq_scan + COALESCE(idx_scan, 0)
		FROM pg_stat_all_tables WHERE relid = 'playground.payment_creations'::regclass`).Scan(&scans)
	if err != nil {
		return 0, errors.New("cannot read creation scan counters")
	}
	return scans, nil
}

// No other client reads this table during the isolated control. PostgreSQL
// publishes a reader's scan counters at disconnect. Require two completed
// scans of the still-hidden row so elapsed time alone can never open the gate.
func awaitScans(ctx context.Context, tx pgx.Tx, start int64) error {
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return errors.New("expected two reads before releasing the fixture")
		case <-tick.C:
			n, err := creationScans(ctx, tx)
			if err != nil || n >= start+2 {
				return err
			}
		}
	}
}
