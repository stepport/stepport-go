//go:build acceptance

package postgresql_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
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

// Only the disposable Compose project supplies administrative credentials.
// The extension receives the separate SELECT-only role.
func TestPostgreSQLPayment(t *testing.T) {
	admin, reader := os.Getenv("POSTGRES_ADMIN_URL"), os.Getenv("POSTGRES_READER_URL")
	if !strings.HasPrefix(admin, "postgres://postgres:") || !strings.HasPrefix(reader, "postgres://payment_reader:") {
		t.Fatal("run scripts/run_postgresql.py with a disposable database")
	}
	a, err := url.Parse(admin)
	r, readErr := url.Parse(reader)
	if err != nil || readErr != nil || a.Hostname() != "127.0.0.1" || a.Port() == "" || a.Host != r.Host ||
		a.Path != "/payments" || a.Path != r.Path || a.RawQuery != "sslmode=disable" || a.RawQuery != r.RawQuery {
		t.Fatal("expected two roles on the same disposable database")
	}
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(httpclient.New(), httpmock.New(), postgresql.New(reader, paymentQuery()))
	if err := suite.Validate(); err != nil {
		t.Fatal("invalid PostgreSQL suite")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	db, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatal("cannot open fixture connection")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if db.Close(ctx) != nil {
			t.Error("cannot close fixture connection")
		}
	})
	var unrelated string
	if db.QueryRow(ctx, `INSERT INTO playground.payment_creations
		VALUES (gen_random_uuid(), gen_random_uuid(), 42, 'BRL', 'DECLINED')
		RETURNING id::text`).Scan(&unrelated) != nil {
		t.Fatal("cannot seed unrelated payment")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		tag, err := db.Exec(ctx, "DELETE FROM playground.payment_creations WHERE id=$1", unrelated)
		if err != nil || tag.RowsAffected() != 1 {
			t.Error("cannot remove sentinel payment")
		}
	})

	for _, outcome := range []string{"P30", "missing", "duplicate", "mismatch"} {
		t.Run(outcome, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			test := observation{db: db, outcome: outcome}
			test.run(t, ctx, suite)
			var isolated bool
			err := db.QueryRow(ctx, `SELECT NOT EXISTS (
				SELECT FROM playground.payment_creations WHERE customer_id=$1
			) AND EXISTS (
				SELECT FROM playground.payment_creations WHERE id=$2 AND amount=42 AND currency='BRL' AND status='DECLINED'
			)`, test.customer, unrelated).Scan(&isolated)
			if err != nil || !isolated || !test.cleaned {
				t.Error("cleanup must remove only this scenario's creations")
			}
		})
	}
}

type observation struct {
	db                *pgx.Conn
	outcome, customer string
	cleaned           bool
}

func (o *observation) run(t *testing.T, ctx context.Context, suite *stepport.Suite) {
	t.Helper()
	options := &godog.Options{
		Format: "progress", Output: io.Discard, DefaultContext: ctx, Strict: true, Concurrency: 1,
	}
	if o.outcome == "P30" {
		options.Paths, options.Tags = []string{"features"}, "@P30"
	} else {
		// Reuse the real assertion on controlled rows, without sending another charge.
		options.FeatureContents = []godog.Feature{{Name: "failure.feature", Contents: []byte(`Feature: Check adverse outcomes
  Scenario: Reject a wrong observation
    Given I generate a UUID as "customerId"
    Then the PostgreSQL query "paymentByCustomer" should return one row using "postgresql/payment.json"
`)}}
	}
	var runs int
	var failure error
	runner := godog.TestSuite{
		Name: "postgresql", Options: options,
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			// Inspect the original journals before StepPort removes its own mocks.
			sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
				runs++
				failure = err
				if err == nil && o.outcome == "P30" {
					return ctx, o.checkReplay(ctx)
				}
				return ctx, nil
			})
			suite.Register(sc)
			sc.StepContext().Before(o.prepare)
		},
	}
	status := runner.Run()
	if runs != 1 {
		t.Errorf("expected one scenario, got %d", runs)
	}
	if o.outcome == "P30" {
		if status != 0 {
			t.Error("payment creation, replay or independent verification failed")
		}
	} else if status == 0 || failure == nil || !strings.HasSuffix(failure.Error(), "paymentByCustomer: "+o.outcome) {
		t.Errorf("expected a %s result from paymentByCustomer", o.outcome)
	}
}

// Reserve a fresh scope immediately after the feature generates its customer.
func (o *observation) prepare(ctx context.Context, _ *godog.Step) (context.Context, error) {
	s, _ := stepport.FromContext(ctx)
	customer, ok := s.Get("customerId")
	if !ok || o.customer != "" {
		return ctx, nil
	}
	o.customer, _ = customer.(string)
	var count int
	if o.db.QueryRow(ctx, "SELECT count(*) FROM playground.payment_creations WHERE customer_id=$1", o.customer).Scan(&count) != nil || count != 0 {
		return ctx, errors.New("expected a fresh customer")
	}
	s.Cleanup(func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if _, err := o.db.Exec(ctx, "DELETE FROM playground.payment_creations WHERE customer_id=$1", o.customer); err != nil {
			return errors.New("cannot remove scenario creations")
		}
		o.cleaned = true
		return nil
	})
	if o.outcome == "P30" {
		return ctx, nil
	}
	id, err := s.UUID()
	if err != nil || s.Set("paymentId", id) != nil {
		return ctx, errors.New("cannot prepare expected ID")
	}
	if o.outcome != "missing" {
		amount := 1250
		if o.outcome == "mismatch" {
			amount++
		}
		_, err = o.db.Exec(ctx, `INSERT INTO playground.payment_creations
			VALUES ($1, $2, $3, 'BRL', 'AUTHORIZED')`, id, o.customer, amount)
		if err == nil && o.outcome == "duplicate" {
			_, err = o.db.Exec(ctx, `INSERT INTO playground.payment_creations
				VALUES (gen_random_uuid(), $1, 9999, 'BRL', 'DECLINED')`, o.customer)
		}
		if err != nil {
			return ctx, errors.New("cannot seed failure case")
		}
	}
	return ctx, nil
}

func (o *observation) checkReplay(ctx context.Context) error {
	state, _ := stepport.FromContext(ctx)
	id, _ := state.Get("paymentId")
	var correct bool
	err := o.db.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(
		id=$2 AND amount=1250 AND currency='BRL' AND status='AUTHORIZED'
	) FROM playground.payment_creations WHERE customer_id=$1`, o.customer, id).Scan(&correct)
	if err != nil || !correct {
		return errors.New("expected one matching creation after replay")
	}
	customer, ok := onlyCall(ctx, "CUSTOMER_URL")
	if !ok || customer.Method != "GET" || customer.URL != "/customers/"+o.customer {
		return errors.New("expected one matching customer call")
	}
	bank, ok := onlyCall(ctx, "BANK_URL")
	var body struct {
		CustomerID, Currency string
		Amount               int64
	}
	if !ok || bank.Method != "POST" || bank.URL != "/authorizations" ||
		json.Unmarshal([]byte(bank.Body), &body) != nil || body.CustomerID != o.customer || body.Amount != 1250 || body.Currency != "BRL" {
		return errors.New("expected one matching bank authorization")
	}
	return nil
}

type call struct{ Method, URL, Body string }

func onlyCall(ctx context.Context, provider string) (call, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, os.Getenv(provider)+"/__admin/requests", nil)
	if err != nil {
		return call{}, false
	}
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return call{}, false
	}
	defer func() { _ = res.Body.Close() }()
	var journal struct{ Requests []struct{ Request call } }
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&journal) != nil || len(journal.Requests) != 1 {
		return call{}, false
	}
	return journal.Requests[0].Request, true
}
