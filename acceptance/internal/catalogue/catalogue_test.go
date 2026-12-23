package catalogue

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
	"github.com/stepport/stepport-go/internal/cataloguetest"
	"github.com/stepport/stepport-go/postgresql"
	"github.com/stepport/stepport-go/rabbitmq"
	"github.com/stepport/stepport-go/redis"
)

// Register the same combinations that the Python corpus checker evaluates.
// No feature is executed and no database connection is opened.
func TestSelectedProviders(t *testing.T) {
	one := postgresql.Query{Name: "example", SQL: "SELECT 1::bigint AS n", Columns: map[string]postgresql.Type{"n": postgresql.BigInt}}
	pg := postgresql.NewResults(postgresql.Reader{
		URL: "postgres://reader:synthetic@localhost/payments", Queries: []postgresql.Query{one},
	}, postgresql.Result{Query: postgresql.Query{
		Name: "paymentHistory", SQL: "SELECT 1::bigint AS n ORDER BY n", Columns: one.Columns,
	}})
	replay := redis.Config{
		Name: "example", Addr: "127.0.0.1:6379", Password: "synthetic",
		RunID: "22222222-2222-4222-8222-222222222222", BeforeCreate: time.Unix(1700000000, 0),
	}
	cache := redis.NewRecords(redis.Reader{
		Addr: replay.Addr, Username: "report_reader", Password: "synthetic", Replay: &replay,
	}, redis.Record{
		Name: "reportResult", Prefix: "playground:" + replay.RunID + ":reports:",
		Bindings: []string{"reportId"}, Format: redis.JSON, TTL: 120 * time.Second,
	})
	contract := load(t, fixture+".json")
	probe := sample{"sample", contract.Forms()}
	commands := rabbitmq.NewPublisher(rabbitmq.PublisherConfig{
		URL: "amqp://command:synthetic@localhost/test", Timeout: time.Second, CleanupTimeout: time.Second, MaxBodyBytes: 65536,
	}, rabbitmq.Destination{Name: "refunds", Exchange: "payment.commands", Key: "payment.refund.v1"})
	events := commands.WithObserver(rabbitmq.Config{
		URL: "amqp://observer:synthetic@localhost/test", SetupTimeout: time.Second, CleanupTimeout: time.Second,
		MaxDeliveries: 32, MaxBodyBytes: 64 << 10, MaxTotalBytes: 1 << 20,
	}, rabbitmq.Binding{Name: "authorizations", Exchange: "payment.events", Key: "payment.authorized.v1"})
	providers := []struct {
		ext       stepport.Extension
		contract  cataloguetest.Contract
		scenarios []*godog.Scenario
	}{
		{pg, load(t, "../../../spec/postgresql.json"), loadScenarios(t, "../../postgresql/features")},
		{cache, load(t, "../../../spec/redis.json"), loadScenarios(t, "../../redis/features")},
		{events, load(t, "../../../spec/rabbitmq.json"), loadScenarios(t, "../../rabbitmq/features")},
		{probe, contract, loadScenarios(t, fixture+".feature")},
	}
	for _, selected := range [][]stepport.Extension{
		nil, {pg}, {cache}, {probe}, {cache, pg}, {pg, cache, probe}, {probe, cache, pg},
		{events}, {events, pg, cache}, {cache, pg, events},
	} {
		s := stepport.New()
		s.Use(httpclient.New(), httpmock.New())
		s.Use(selected...)
		for _, provider := range providers {
			owner := provider.ext.Name()
			if slices.ContainsFunc(selected, func(e stepport.Extension) bool { return e.Name() == owner }) {
				if err := check(s, owner, provider.contract, provider.scenarios); err != nil {
					t.Fatalf("%s: %v", owner, err)
				}
				continue
			}
			for _, f := range provider.contract.Forms() {
				if _, err := s.Match(f.Example); !errors.Is(err, stepport.ErrUndefined) {
					t.Fatalf("unexpected match for unregistered %s: %v", f.ID, err)
				}
			}
		}
	}
}

func TestStorageReplayRequiresBothChecks(t *testing.T) {
	for _, tc := range []struct{ owner, tag string }{{"postgresql", "@P30"}, {"redis", "@P31"}} {
		t.Run(tc.owner, func(t *testing.T) {
			c := load(t, "../../../spec/"+tc.owner+".json")
			s := stepport.New()
			s.Use(httpclient.New(), httpmock.New(), sample{tc.owner, c.Forms()})
			scenarios := loadScenarios(t, "../../"+tc.owner+"/features")
			if err := checkReplay(s, c.Step, scenarios, tc.tag); err != nil {
				t.Fatal(err)
			}

			// The first check still covers the example, but cannot prove replay.
			for _, scenario := range scenarios {
				var replay bool
				for _, tag := range scenario.Tags {
					replay = replay || tag.Name == tc.tag
				}
				if !replay {
					continue
				}
				for i, step := range slices.Backward(scenario.Steps) {
					if step.Text == c.Step.Example {
						scenario.Steps = slices.Delete(scenario.Steps, i, i+1)
						break
					}
				}
			}
			if err := check(s, tc.owner, c, scenarios); err != nil {
				t.Fatal(err)
			}
			if err := checkReplay(s, c.Step, scenarios, tc.tag); err == nil || !strings.Contains(err.Error(), "again after replay") {
				t.Fatalf("expected missing replay check, got %v", err)
			}
		})
	}
}

type sample struct {
	owner string
	forms []cataloguetest.Form
}

func (s sample) Name() string { return s.owner }

func (s sample) Register(r *stepport.Registry) error {
	for _, f := range s.forms {
		r.Step(stepport.Step{ID: f.ID, Pattern: f.Pattern, Example: f.Example, Usage: "Test only."},
			func(context.Context, stepport.Arguments) error { panic("catalogue checks must never run a handler") })
	}
	return nil
}

const fixture = "../../../internal/cataloguetest/testdata/multiple"

func TestMultipleForms(t *testing.T) {
	c := load(t, fixture+".json")
	scenarios := loadScenarios(t, fixture+".feature")
	s := stepport.New()
	s.Use(sample{"sample", c.Forms()})
	if err := check(s, "sample", c, scenarios); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		edit func(*cataloguetest.Contract)
		want string
	}{
		{"wrong case", func(c *cataloguetest.Contract) { c.StepCases[3].Expected = c.Step.ID }, "got undefined"},
		{"duplicate ID", func(c *cataloguetest.Contract) { c.AdditionalSteps[0].ID = c.Step.ID }, "unique"},
		{"wrong order", func(c *cataloguetest.Contract) {
			c.AdditionalSteps[0], c.AdditionalSteps[1] = c.AdditionalSteps[1], c.AdditionalSteps[0]
		}, "registration order"},
		{"missing form", func(c *cataloguetest.Contract) { c.AdditionalSteps = c.AdditionalSteps[:1] }, "differs"},
		{"registration drift", func(c *cataloguetest.Contract) { c.Step.Pattern = "sample 1" }, "differs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			modified := load(t, fixture+".json")
			tc.edit(&modified)
			if err := check(s, "sample", modified, scenarios); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}

	partial := stepport.New()
	partial.Use(sample{"sample", c.Forms()[:2]})
	if err := check(partial, "sample", c, scenarios); err == nil || !strings.Contains(err.Error(), "got 2") {
		t.Fatalf("expected a missing registration, got %v", err)
	}

	// A literal from another provider overlaps the first form's integer slot.
	s.Use(sample{"other", []cataloguetest.Form{{ID: "other.one", Pattern: "sample 1", Example: "sample 1"}}})
	if err := check(s, "sample", c, scenarios); !errors.Is(err, stepport.ErrAmbiguous) {
		t.Fatalf("expected an ambiguous example, got %v", err)
	}
}

func TestPassingExamples(t *testing.T) {
	c := load(t, fixture+".json")
	s := stepport.New()
	s.Use(sample{"sample", c.Forms()})
	data, err := os.ReadFile(fixture + ".feature")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ from, to, want string }{
		{"sample 1", "sample 2", "sample.one: no passing"},
		{"| 1250", "| 9999", "sample.rows: no passing"},
		{"| name", "| key", "unexpected column"},
		{`"""json`, `"""yaml`, "sample.body: no passing"},
		{`"amount":1250`, `"amount":9`, "sample.body: no passing"},
		{"@needs-sample", "@expected-failure @needs-sample", "no passing"},
		{"@needs-sample", "@needs-redis", "requires @needs-sample"},
		{"@needs-sample", "", "requires @needs-sample"},
		{"@P90", "@P90 @needs-redis", "only prerequisite"},
		{"sample rows", "sample 1", "unexpected argument shape"},
		{"sample body", "sample 1", "unexpected argument shape"},
	} {
		t.Run(tc.to, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "changed.feature")
			if err := os.WriteFile(path, []byte(strings.Replace(string(data), tc.from, tc.to, 1)), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := check(s, "sample", c, loadScenarios(t, path)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}
