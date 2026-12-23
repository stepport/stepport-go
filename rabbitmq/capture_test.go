package rabbitmq

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

const (
	verifiedStock = begin + "\n" + stockReceipt + `"2s"` + "\n"
	saveStock     = `And I save the RabbitMQ observer "stock" field "$.properties.messageId" as "batch"`
	stockCount    = `Then the RabbitMQ observer "stock" delivery count over "100ms" should equal `
)

func TestPortableCaptures(t *testing.T) {
	data, err := os.ReadFile("../spec/rabbitmq-capture.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Event    map[string]any
		Captures []struct {
			Path     string
			Expected any
			Reject   bool
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if decoder.Decode(&cases) != nil || len(cases.Captures) == 0 {
		t.Fatal("invalid capture examples")
	}
	d := changed()
	// The fixture matches the same number without its original decimal scale.
	d.body = bytes.Replace(d.body, []byte("0993"), []byte("0993.0"), 1)
	actual, err := envelope(d)
	if err != nil || !reflect.DeepEqual(actual, cases.Event) {
		t.Fatal("delivery differs from the portable example")
	}
	for _, tc := range cases.Captures {
		t.Run(tc.Path, func(t *testing.T) {
			failure, want := "", tc.Expected
			if tc.Reject {
				failure, want = "one non-null", "batch-42"
			}
			step := strings.Replace(saveStock, "$.properties.messageId", tc.Path, 1)
			state := probeSteps(t, verifiedStock+step, failure, nil, d)
			if got, ok := state.Get("batch"); !ok || !reflect.DeepEqual(got, want) {
				t.Error("lost field type, precision or prior value")
			}
		})
	}
}

func TestCaptureBoundaries(t *testing.T) {
	unsupported := changed()
	unsupported.headers["rank"] = []byte("PRIVATE")
	for _, tc := range []struct {
		name, steps, want string
		events            []delivery
	}{
		{"before verification", begin + "\n" + saveStock, "no verified", []delivery{changed()}},
		{"other scenario", verifiedStock + " Scenario: Fresh\n" + saveStock, "not running", []delivery{changed()}},
		{"other observer", verifiedStock + `Given I start the RabbitMQ observer "other"` + "\n" + strings.Replace(saveStock, "stock", "other", 1), "no verified", []delivery{changed()}},
		{"duplicate match", verifiedStock + saveStock, "ambiguous RabbitMQ delivery", []delivery{changed(), changed()}},
		{"duplicate count", begin + "\n" + stockCount + "2\n" + saveStock, "ambiguous RabbitMQ delivery", []delivery{changed(), changed()}},
		{"zero count", begin + "\n" + stockCount + "0\n" + saveStock, "no verified", nil},
		{"unsupported", begin + "\n" + stockCount + "1\n" + saveStock, "unsupported RabbitMQ", []delivery{unsupported}},
		{"table", verifiedStock + saveStock + "\n | PRIVATE |", "expected only", []delivery{changed()}},
		{"key", verifiedStock + strings.Replace(saveStock, "batch", "PRIVATE.key", 1), "cannot save", []delivery{changed()}},
		{"selector", verifiedStock + strings.Replace(saveStock, "$.properties.messageId", "$[PRIVATE", 1), "one non-null", []delivery{changed()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := probeSteps(t, tc.steps, tc.want, nil, tc.events...)
			if value, _ := state.Get("batch"); value != "batch-42" {
				t.Fatal("failed capture changed the prior variable")
			}
		})
	}
}

func TestCaptureFrozenWithinObserver(t *testing.T) {
	unrelated := changed()
	unrelated.routingKey = "another.route"
	different := changed()
	different.messageID = "PRIVATE"
	steps := verifiedStock + `Given I start the RabbitMQ observer "other"
Then the RabbitMQ observer "other" delivery count over "100ms" should equal 2
` + saveStock + `
And I save the RabbitMQ observer "stock" field "$.headers.rank.value" as "rank"`
	after := func(ctx context.Context, step *godog.Step, _ error) {
		if !strings.Contains(step.Text, "should receive") {
			return
		}
		o := ctx.Value(observersKey{}).(observers)["stock"]
		// A later match, followed by another non-match, cannot change the
		// frozen selection or force a fresh scan during either capture.
		if o.add(changed()) != nil || o.add(different) != nil {
			t.Error("could not record later events")
		}
	}
	state := probeSteps(t, steps, "", after, unrelated, changed(), different)
	id, _ := state.Get("batch")
	rank, _ := state.Get("rank")
	if id != "stock-change-7" || rank != json.Number("1") {
		t.Fatal("capture did not use the uniquely verified delivery")
	}
}

func TestCaptureAfterCount(t *testing.T) {
	d := changed()
	d.body = []byte(`{"label":"${batch}","flags":[true,false]}`)
	steps := begin + `
Given I start the RabbitMQ observer "other"
Then the RabbitMQ observer "stock" delivery count over "100ms" should equal 1
And the RabbitMQ observer "other" delivery count over "100ms" should equal 1
And I save the RabbitMQ observer "stock" field "$.properties.messageId" as "original"
And I save the RabbitMQ observer "other" field "$.properties.messageId" as "second"
And I save the RabbitMQ observer "stock" field "$.body.flags[-1]" as "flag"
And I save the RabbitMQ observer "stock" field "$.body.label" as "literal"`
	state := probeSteps(t, steps, "", nil, d)
	for key, want := range map[string]any{
		"original": "stock-change-7", "second": "other-id", "flag": false, "literal": "${batch}",
	} {
		if got, ok := state.Get(key); !ok || got != want {
			t.Errorf("incorrect capture for %s", key)
		}
	}
}

func TestSelectionInvalidation(t *testing.T) {
	for _, tc := range []struct{ step, want string }{
		{strings.Replace(checkStock, "stock.json", "PRIVATE.json", 1), "invalid RabbitMQ event fixture"},
		{strings.Replace(checkStock, "100ms", "0s", 1), "bounded duration"},
		{stockCount + "0", "excess deliveries"},
		{strings.Replace(stockCount, "100ms", "0s", 1) + "1", "bounded"},
	} {
		probed := false
		after := func(ctx context.Context, _ *godog.Step, err error) {
			if err != nil {
				probed = true
				if err := capture(ctx, stepport.Arguments{Values: []string{"stock", "$.body.sku", "batch"}}); err == nil || !strings.Contains(err.Error(), "no verified") {
					t.Error("failed verification left a selection")
				}
			}
		}
		state := probeSteps(t, verifiedStock+tc.step, tc.want, after, changed())
		if value, _ := state.Get("batch"); !probed || value != "batch-42" {
			t.Error("failed to test invalidation before cleanup")
		}
	}
	after := func(ctx context.Context, step *godog.Step, _ error) {
		if strings.Contains(step.Text, "should receive") {
			ctx.Value(observersKey{}).(observers)["stock"].fail(errors.New("PRIVATE"))
		}
	}
	probeSteps(t, verifiedStock+saveStock, "no verified", after, changed())
}

func TestArrivalDuringComparison(t *testing.T) {
	o := newObservation(transportConfig())
	if err := o.add(changed()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	comparisons := 0
	err := await(ctx, o, stock, func(any) (bool, error) {
		comparisons++
		if comparisons == 1 {
			done := make(chan error, 1)
			go func() { done <- o.add(changed()) }()
			return true, <-done
		}
		return true, nil
	})
	if err != nil || comparisons != 2 || !o.selected.ambiguous || o.selected.only != nil {
		t.Fatal("matching delivery arrived before success but was not included")
	}
}
