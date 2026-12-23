package stepport

import (
	"encoding/json"
	"testing"
	"time"
)

// Review normalized examples with the existing assertion API. No AMQP
// dependency, registration, broker or wall-clock sleeps belong in this test.
func TestRabbitMQReview(t *testing.T) {
	var review struct {
		Version          int
		Status, Protocol string
		Messages         map[string]map[string]any
		Comparisons      []struct {
			Name, Message, Path string
			Expected            any
			Match               bool
		}
		WindowMs int
		Windows  []struct {
			Name, Loss, Outcome string
			ArrivalsMs          []int
			ObservedMs, Count   int
		}
	}
	readVectors(t, "rabbitmq-review.json", &review)
	if review.Version != 1 || review.Status != "implemented" || review.Protocol != "AMQP 0-9-1" {
		t.Fatal("expected the implemented AMQP 0-9-1 review contract, version 1")
	}

	sc := newScenario(time.Now, nil)
	// Pin the boundary between the HTTP creation, the event and the command.
	event := review.Messages["authorization"]
	if err := sc.Match(map[string]any{
		"paymentId": "#{uuid}", "amount": json.Number("1250"), "currency": "BRL", "status": "AUTHORIZED",
	}, event["body"], MatchOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := sc.Set("observed", event); err != nil {
		t.Fatal(err)
	}
	id, err := sc.Resolve("observed.body.paymentId")
	if err != nil {
		t.Fatal(err)
	}
	if err := sc.Match(map[string]any{"paymentId": id}, review.Messages["refund"]["body"], MatchOptions{}); err != nil {
		t.Fatal("refund must target the payment from the observed event")
	}

	type result struct {
		message string
		match   bool
	}
	seen := make(map[result]bool)
	for _, c := range review.Comparisons {
		t.Run(c.Message+"/"+c.Name, func(t *testing.T) {
			nodes, err := JSONPath(review.Messages[c.Message], c.Path)
			if err != nil || len(nodes) != 1 {
				t.Fatalf("expected one value at %s, got %d (error %v)", c.Path, len(nodes), err)
			}
			match := sc.Match(c.Expected, nodes[0], MatchOptions{Literal: true}) == nil
			if match != c.Match {
				t.Fatalf("%s match = %t, want %t", c.Path, match, c.Match)
			}
		})
		seen[result{c.Message, c.Match}] = true
	}
	for _, name := range []string{"authorization", "refund", "stock"} {
		if !seen[result{name, true}] || !seen[result{name, false}] {
			t.Errorf("missing positive or negative comparison for %s", name)
		}
	}

	// Each timeline describes all deliveries in one isolated observation.
	// A short or interrupted history cannot prove a count, even zero.
	if review.WindowMs != 2000 || len(review.Windows) == 0 {
		t.Fatal("expected two-second observation examples")
	}
	for _, sample := range review.Windows {
		t.Run("window/"+sample.Name, func(t *testing.T) {
			var count int
			for _, ms := range sample.ArrivalsMs {
				if ms < 0 || ms > sample.ObservedMs {
					t.Fatal("arrival outside the recorded history")
				}
				if ms < review.WindowMs {
					count++
				}
			}
			outcome := "match"
			switch {
			case count > sample.Count:
				outcome = "excess"
			case sample.Loss != "" || sample.ObservedMs < review.WindowMs:
				outcome = "incomplete"
			case count < sample.Count:
				outcome = "missing"
			}
			if outcome != sample.Outcome {
				t.Fatalf("got %s, want %s", outcome, sample.Outcome)
			}
		})
	}
}
