package rabbitmq

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// Replay the portable timelines against the real counter. The assertion
// can begin after the entire recorded interval has elapsed.
func TestRecordedWindows(t *testing.T) {
	var review struct {
		WindowMs int
		Windows  []struct {
			Name, Loss, Outcome string
			ArrivalsMs          []int
			ObservedMs, Count   int
		}
	}
	data, err := os.ReadFile("../spec/rabbitmq-review.json")
	if err != nil || json.Unmarshal(data, &review) != nil || len(review.Windows) == 0 {
		t.Fatal("missing RabbitMQ timelines")
	}
	for _, tc := range review.Windows {
		t.Run(tc.Name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cfg := transportConfig()
				if tc.Loss == "overflow" {
					cfg.MaxDeliveries = 1
				}
				o := newObservation(cfg)
				advance := func(ms int) {
					time.Sleep(time.Duration(ms)*time.Millisecond - time.Since(o.ready))
				}
				for _, ms := range tc.ArrivalsMs {
					advance(ms)
					_ = o.add(changed())
				}
				advance(tc.ObservedMs)
				if tc.Loss == "disconnect" {
					o.fail(errors.New("observer lost"))
				}
				ctx := t.Context()
				if tc.ObservedMs < review.WindowMs && tc.Loss == "" {
					var cancel context.CancelFunc
					ctx, cancel = context.WithDeadline(ctx, time.Now())
					defer cancel()
				}
				start := time.Now()
				err := countDeliveries(ctx, o, stock, time.Duration(review.WindowMs)*time.Millisecond, tc.Count)
				if tc.Outcome == "match" && err != nil || tc.Outcome != "match" && (err == nil || !strings.Contains(err.Error(), tc.Outcome)) {
					t.Fatalf("expected %s, got %v", tc.Outcome, err)
				}
				if time.Since(start) != 0 {
					t.Fatal("restarted an expired window")
				}
			})
		})
	}
}

func TestCountWindow(t *testing.T) {
	const interval = time.Second
	const inside = interval - time.Nanosecond
	for _, tc := range []struct {
		name    string
		want    int
		elapsed time.Duration
		reason  string
	}{
		{"missing", 1, interval, "missing deliveries"},
		{"absence", 0, interval, ""},
		{"one", 1, interval, ""},
		{"late duplicate", 1, inside, "excess deliveries"},
		{"unexpected", 0, inside, "excess deliveries"},
		{"disconnect", 0, inside, "incomplete observation"},
		{"overflow", 1, inside, "incomplete observation"},
		{"cancel", 1, inside, "incomplete observation"},
		{"short deadline", 1, inside, "incomplete observation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cfg := transportConfig()
				if tc.name == "overflow" {
					cfg.MaxDeliveries = 1
				}
				o := newObservation(cfg)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tc.name == "short deadline" {
					var stop context.CancelFunc
					ctx, stop = context.WithTimeout(ctx, inside)
					defer stop()
				}
				if tc.want == 1 && tc.name != "missing" {
					if err := o.add(changed()); err != nil {
						t.Fatal(err)
					}
				}
				time.Sleep(100 * time.Millisecond) // scenario action
				go func() {
					time.Sleep(inside - time.Since(o.ready))
					switch tc.name {
					case "disconnect":
						o.fail(errors.New("RabbitMQ observer channel lost"))
					case "cancel":
						cancel()
					case "late duplicate", "unexpected", "overflow":
						_ = o.add(changed())
					}
				}()
				err := countDeliveries(ctx, o, stock, interval, tc.want)
				if elapsed := time.Since(o.ready); elapsed != tc.elapsed {
					t.Fatalf("returned after %s, want %s", elapsed, tc.elapsed)
				}
				if tc.reason == "" {
					if err != nil {
						t.Fatal(err)
					}
					return
				}
				if err == nil {
					t.Fatal("unexpected success")
				}
				for _, part := range []string{tc.reason, "observer stock primary route", "expected", "observed", "elapsed", "window 1s"} {
					if !strings.Contains(err.Error(), part) {
						t.Fatalf("missing %q in %v", part, err)
					}
				}
				if tc.name == "cancel" && !errors.Is(err, context.Canceled) || tc.name == "short deadline" && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatal("lost cancellation cause")
				}
			})
		})
	}
}

func TestCountRoute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newObservation(transportConfig())
		other := changed()
		other.routingKey = "PRIVATE"
		duplicate := changed()
		duplicate.messageID, duplicate.correlationID = "PRIVATE", "PRIVATE"
		duplicate.body = []byte("PRIVATE")
		// Several events between two snapshots, including a malformed
		// duplicate whose metadata would fail the receipt fixture.
		for _, d := range []delivery{other, changed(), duplicate} {
			if err := o.add(d); err != nil {
				t.Fatal(err)
			}
		}
		err := countDeliveries(t.Context(), o, stock, time.Second, 1)
		if err == nil || !strings.Contains(err.Error(), "expected 1, observed 2") || strings.Contains(err.Error(), "PRIVATE") || time.Since(o.ready) != 0 {
			t.Fatalf("expected safe early failure: %v", err)
		}
		if err := countDeliveries(t.Context(), o, stock, time.Second, 2); err != nil {
			t.Fatal(err)
		}
		topic := stock
		topic.Key = "#"
		if err := countDeliveries(t.Context(), o, topic, time.Second, 3); err != nil {
			t.Fatal(err)
		}
		if time.Since(o.ready) != time.Second {
			t.Fatal("read-only checks must reuse the same interval")
		}
	})
}

func TestCountUsage(t *testing.T) {
	const count = `Then the RabbitMQ observer "stock" delivery count over "1ms" should equal 1`
	exercise(t, count, "not running")
	exercise(t, begin+"\n"+count, "", changed())
	exercise(t, begin+"\n"+strings.Replace(count, "equal 1", "equal 0", 1), "")
	for _, tc := range []struct{ from, to, want string }{
		{"1ms", "0s", "bounded"},
		{"1ms", "31s", "bounded"},
		{"1ms", "PRIVATE", "bounded"},
		{"equal 1", "equal 33", "delivery limit"},
		{"equal 1", "equal 99999999999999999999999", "delivery limit"},
		{"equal 1", "equal 1\n  | PRIVATE |", "bounded"},
	} {
		exercise(t, begin+"\n"+strings.Replace(count, tc.from, tc.to, 1), tc.want)
	}
}
