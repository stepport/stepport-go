package rabbitmq

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

var stock = Binding{Name: "stock", Exchange: "warehouse.events", Key: "stock.changed.v1"}

func TestRegistration(t *testing.T) {
	for _, defs := range [][]Binding{nil, {stock, stock}, {{Name: "PRIVATE!", Exchange: stock.Exchange, Key: stock.Key}}} {
		s := stepport.New()
		s.Use(New(transportConfig(), defs...))
		if err := s.Validate(); err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatal("expected safe validation error")
		}
	}
	for _, duration := range []time.Duration{-1, time.Hour} {
		c := transportConfig()
		c.MaxWait = duration
		s := stepport.New()
		s.Use(New(c, stock))
		if s.Validate() == nil {
			t.Fatal("invalid deadline")
		}
	}
	b := stock
	b.AdditionalKeys = []string{"stock.changed.v2"}
	ext := New(transportConfig(), b)
	b.AdditionalKeys[0] = b.Key
	s := stepport.New()
	s.Use(ext)
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}

func changed() delivery {
	return delivery{exchange: stock.Exchange, routingKey: stock.Key, messageID: "stock-change-7", correlationID: "batch-42",
		contentType: "application/json", typ: stock.Key, headers: map[string]any{"correlationId": "import-8", "zone": "north", "rank": int32(1), "active": false},
		body: []byte(`{"sku":"book-1","delta":-2,"revision":9007199254740993,"warehouse":null}`)}
}

const expectedStock = `{
 "exchange":"warehouse.events","routingKey":"stock.changed.v1",
 "properties":{"messageId":"stock-change-7","correlationId":"${batch}","contentType":"application/json","type":"stock.changed.v1"},
 "headers":{"correlationId":{"type":"longstr","value":"import-8"},"zone":{"type":"longstr","value":"north"},"rank":{"type":"int32","value":1},"active":{"type":"bool","value":false}},
 "body":{"sku":"book-1","delta":-2,"revision":9007199254740993,"warehouse":null}
}`

const begin = `Given I start the RabbitMQ observer "stock"`
const stockReceipt = `Then the RabbitMQ observer "stock" should receive an event matching "stock.json" within `
const checkStock = stockReceipt + `"100ms"`

func TestObservedEvent(t *testing.T) {
	wrongProperty := changed()
	wrongProperty.correlationID = "import-8"
	wrongBody := changed()
	wrongBody.body = []byte(`{"sku":"PRIVATE"}`)
	unrelated := changed()
	unrelated.routingKey = "inventory.moved"
	unrelated.body = []byte("PRIVATE")
	for _, tc := range []struct {
		name   string
		events []delivery
		want   string
	}{
		{"immediate", []delivery{changed()}, ""},
		{"unrelated then match", []delivery{unrelated, wrongProperty, changed()}, ""},
		{"duplicates establish receipt", []delivery{changed(), changed()}, ""},
		{"cannot combine partial matches", []delivery{wrongProperty, wrongBody}, "no matching event"},
		{"wrong route", []delivery{unrelated}, "unexpected routes"},
		{"empty", nil, "no deliveries"},
	} {
		t.Run(tc.name, func(t *testing.T) { exercise(t, begin+"\n"+checkStock, tc.want, tc.events...) })
	}
	for _, tc := range []struct {
		name string
		edit func(*delivery)
		want string
	}{
		{"invalid JSON", func(d *delivery) { d.body = []byte("PRIVATE") }, "malformed JSON"},
		{"duplicate keys", func(d *delivery) { d.body = []byte(`{"a":1,"a":1}`) }, "malformed JSON"},
		{"too large", func(d *delivery) { d.body = make([]byte, 65537) }, "body byte limit"},
		{"exchange", func(d *delivery) { d.exchange = "other.events" }, "unexpected routes"},
		{"message ID", func(d *delivery) { d.messageID = "PRIVATE" }, "no matching event"},
		{"type", func(d *delivery) { d.typ = "stock.changed.v2" }, "no matching event"},
		{"content type", func(d *delivery) { d.contentType = "text/plain" }, "no matching event"},
		{"header and property", func(d *delivery) { d.headers["correlationId"] = d.correlationID }, "no matching event"},
		{"int64 header", func(d *delivery) { d.headers["rank"] = int64(1) }, "no matching event"},
		{"unsupported header", func(d *delivery) { d.headers["rank"] = []byte("PRIVATE") }, "unsupported RabbitMQ"},
		{"number precision", func(d *delivery) { d.body = []byte(strings.Replace(string(d.body), "0993", "0992", 1)) }, "no matching event"},
		{"null vs missing", func(d *delivery) { d.body = []byte(strings.Replace(string(d.body), `,"warehouse":null`, "", 1)) }, "no matching event"},
		{"wrong body type", func(d *delivery) { d.body = []byte(strings.Replace(string(d.body), "-2", `"-2"`, 1)) }, "no matching event"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := changed()
			tc.edit(&d)
			exercise(t, begin+"\n"+checkStock, tc.want, d)
		})
	}
}

func TestObserverUsage(t *testing.T) {
	for _, tc := range []struct{ steps, want string }{
		{checkStock, "not running"},
		{strings.Replace(begin, "stock", "unknown", 1), "registered RabbitMQ"},
		{begin + "\n" + begin, "already started"},
		{begin + "\n  | unexpected |", "registered RabbitMQ"},
		{begin + "\n" + strings.Replace(checkStock, "100ms", "0s", 1), "bounded duration"},
		{begin + "\n" + strings.Replace(checkStock, "100ms", "31s", 1), "bounded duration"},
		{begin + "\n" + strings.Replace(checkStock, "stock.json", "PRIVATE.json", 1), "invalid RabbitMQ event fixture"},
	} {
		exercise(t, tc.steps, tc.want)
	}
}

func exercise(t *testing.T, steps, want string, events ...delivery) {
	t.Helper()
	probeSteps(t, steps, want, nil, events...)
}

func probeSteps(t *testing.T, steps, want string, after func(context.Context, *godog.Step, error), events ...delivery) *stepport.Scenario {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	for file, data := range map[string]string{"suite.yaml": "fixtures: .\n", "stock.json": expectedStock} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	other := stock
	other.Name = "other"
	e := New(transportConfig(), stock, other).(extension)
	active := observers{}
	e.open = func(_ context.Context, c Config, b Binding) (*observation, error) {
		if active[b.Name] != nil {
			t.Fatal("opened twice")
		}
		opened := newObservation(c)
		active[b.Name] = opened
		for _, d := range events {
			if b.Name == "other" {
				d.messageID = "other-id"
			}
			if err := opened.add(d); err != nil {
				break
			}
		}
		return opened, nil
	}
	s := stepport.New(stepport.WithConfig(filepath.Join(dir, "suite.yaml")))
	s.Use(e)
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	var failure error
	var state *stepport.Scenario
	opts := &godog.Options{Strict: true, Output: io.Discard, Format: "progress", Concurrency: 1,
		FeatureContents: []godog.Feature{{Name: "inventory.feature", Contents: []byte("Feature: Stock\n Scenario: Test\n" + steps)}}}
	runner := godog.TestSuite{Name: "stock", Options: opts, ScenarioInitializer: func(sc *godog.ScenarioContext) {
		s.Register(sc)
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			state, _ = stepport.FromContext(ctx)
			return ctx, state.Set("batch", "batch-42")
		})
		if after != nil {
			sc.StepContext().After(func(ctx context.Context, step *godog.Step, _ godog.StepResultStatus, err error) (context.Context, error) {
				after(ctx, step, err)
				return ctx, nil
			})
		}
		sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
			failure = err
			return ctx, nil
		})
	}}
	// This suite uses only recorded deliveries. Let time advance when
	// observation blocks, independently of scheduler and filesystem load.
	var status int
	synctest.Test(t, func(*testing.T) {
		status = runner.Run()
	})
	if want == "" {
		if status != 0 || failure != nil || len(active) == 0 {
			t.Fatalf("expected receipt, got %v", failure)
		}
	} else if status == 0 || failure == nil || !strings.Contains(failure.Error(), want) || strings.Contains(failure.Error(), "PRIVATE") {
		t.Fatalf("expected %q, got %v", want, failure)
	}
	for _, opened := range active {
		if _, _, err := opened.snapshot(); err == nil || opened.selected != (selection{}) {
			t.Fatal("missing scenario cleanup")
		}
	}
	return state
}

func TestIndependentScenarios(t *testing.T) {
	// Independent suites can use the same registration concurrently. Keep
	// both observers open until each scenario has its own state.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opened := make(chan *observation, 2)
	release := make(chan struct{})
	status := make(chan int, 2)
	e := New(transportConfig(), stock).(extension)
	e.open = func(ctx context.Context, c Config, _ Binding) (*observation, error) {
		o := newObservation(c)
		opened <- o
		select {
		case <-release:
			return o, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	for range 2 {
		go func() {
			s := stepport.New()
			s.Use(e)
			opts := &godog.Options{Strict: true, Output: io.Discard, Format: "progress", DefaultContext: ctx,
				FeatureContents: []godog.Feature{{Name: "inventory.feature", Contents: []byte("Feature: Stock\n Scenario: Start\n" + begin)}}}
			runner := godog.TestSuite{Name: "stock", Options: opts, ScenarioInitializer: s.Register}
			status <- runner.Run()
		}()
	}
	var active []*observation
	for range 2 {
		select {
		case o := <-opened:
			active = append(active, o)
		case <-ctx.Done():
			t.Fatal("observers could not start independently")
		}
	}
	close(release)
	for range 2 {
		if <-status != 0 {
			t.Fatal("failed to run isolated observer")
		}
	}
	for _, o := range active {
		if _, _, err := o.snapshot(); err == nil {
			t.Fatal("observer survived its scenario")
		}
	}
}

func TestReceiptDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newObservation(transportConfig())
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		go func() { time.Sleep(time.Millisecond); _ = o.add(changed()) }()
		err := await(ctx, o, stock, func(any) (bool, error) { time.Sleep(time.Second); return true, nil })
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("match after deadline: %v", err)
		}
	})
	for _, cause := range []string{"disconnect", "cancel"} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			o := newObservation(transportConfig())
			lost := errors.New("observer lost")
			go func() {
				time.Sleep(time.Millisecond)
				if cause == "disconnect" {
					o.fail(lost)
				} else {
					cancel()
				}
			}()
			err := await(ctx, o, stock, func(any) (bool, error) { return true, nil })
			if cause == "disconnect" && !errors.Is(err, lost) || cause == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatalf("unexpected evidence: %v", err)
			}
		})
	}
}
