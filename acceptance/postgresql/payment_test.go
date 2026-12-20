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
	"slices"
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
func openFixture(t *testing.T) (db *pgx.Conn, reader, unrelated string) {
	t.Helper()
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
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	db, err = pgx.Connect(ctx, admin)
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
	var owner string
	if db.QueryRow(ctx, `INSERT INTO playground.payment_creations
		VALUES (gen_random_uuid(), gen_random_uuid(), 42, 'BRL', 'DECLINED')
		RETURNING id::text, customer_id::text`).Scan(&unrelated, &owner) != nil {
		t.Fatal("cannot seed unrelated payment")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		tag, err := db.Exec(ctx, "DELETE FROM playground.payment_creations WHERE id=$1 AND customer_id=$2", unrelated, owner)
		if err != nil || tag.RowsAffected() != 1 {
			t.Error("cannot remove sentinel payment")
		}
	})

	return db, reader, unrelated
}

func TestPostgreSQLPayment(t *testing.T) {
	db, reader, unrelated := openFixture(t)
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(httpclient.New(), httpmock.New(), postgresql.New(reader, paymentQuery()))
	if err := suite.Validate(); err != nil {
		t.Fatal("invalid PostgreSQL suite")
	}

	for _, outcome := range []string{"P30", "missing", "duplicate", "mismatch"} {
		t.Run(outcome, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			test := observation{db: db, outcome: outcome}
			test.run(t, ctx, suite)
			test.checkIsolation(t, unrelated)
		})
	}
}

func (o *observation) checkIsolation(t *testing.T, unrelated string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	var isolated bool
	err := o.db.QueryRow(ctx, `SELECT NOT EXISTS (
		SELECT FROM playground.payment_creations WHERE customer_id=$1
	) AND EXISTS (
		SELECT FROM playground.payment_creations WHERE id=$2 AND amount=42 AND currency='BRL' AND status='DECLINED'
	)`, o.customer, unrelated).Scan(&isolated)
	if err != nil || !isolated || !o.cleaned {
		t.Error("cleanup must remove only this scenario's creations")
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
	if _, ok := s.Get("customerId"); !ok || o.customer != "" {
		return ctx, nil
	}
	if err := o.reserve(ctx, s); err != nil {
		return ctx, err
	}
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

func (o *observation) reserve(ctx context.Context, s *stepport.Scenario) error {
	customer, _ := s.Get("customerId")
	o.customer, _ = customer.(string)
	var count int
	if o.db.QueryRow(ctx, "SELECT count(*) FROM playground.payment_creations WHERE customer_id=$1", o.customer).Scan(&count) != nil || count != 0 {
		return errors.New("expected a fresh customer")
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
	return nil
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
	return o.checkCalls(ctx, 1250)
}

// Inspect the complete, unfiltered journals, including any unmatched requests.
// WireMock does not guarantee chronological order.
func (o *observation) checkCalls(ctx context.Context, amounts ...int64) error {
	customers, ok := calls(ctx, "CUSTOMER_URL")
	if !ok || len(customers) != len(amounts) {
		return errors.New("unexpected number of customer calls")
	}
	for _, customer := range customers {
		if customer.Method != "GET" || customer.URL != "/customers/"+o.customer {
			return errors.New("unexpected customer lookup")
		}
	}
	bank, ok := calls(ctx, "BANK_URL")
	if !ok || len(bank) != len(amounts) {
		return errors.New("unexpected number of bank calls")
	}
	var actual []int64
	for _, authorization := range bank {
		var body struct {
			CustomerID, Currency string
			Amount               int64
		}
		if authorization.Method != "POST" || authorization.URL != "/authorizations" ||
			json.Unmarshal([]byte(authorization.Body), &body) != nil || body.CustomerID != o.customer || body.Currency != "BRL" {
			return errors.New("unexpected bank authorization")
		}
		actual = append(actual, body.Amount)
	}
	slices.Sort(actual)
	if !slices.Equal(actual, amounts) {
		return errors.New("unexpected authorization amounts")
	}
	return nil
}

type call struct{ Method, URL, Body string }

func calls(ctx context.Context, provider string) ([]call, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, os.Getenv(provider)+"/__admin/requests", nil)
	if err != nil {
		return nil, false
	}
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer func() { _ = res.Body.Close() }()
	var journal struct {
		Requests               []struct{ Request call }
		Meta                   struct{ Total *int }
		RequestJournalDisabled *bool
	}
	decoder := json.NewDecoder(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK || decoder.Decode(&journal) != nil || decoder.Decode(new(any)) != io.EOF ||
		journal.RequestJournalDisabled == nil || *journal.RequestJournalDisabled ||
		journal.Requests == nil || journal.Meta.Total == nil || *journal.Meta.Total != len(journal.Requests) {
		return nil, false
	}
	var result []call
	for _, event := range journal.Requests {
		result = append(result, event.Request)
	}
	return result, true
}
