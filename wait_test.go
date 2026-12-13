package stepport

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestWaitConfiguration(t *testing.T) {
	for _, tc := range []struct{ yaml, want string }{
		{"{timeout: 0s}", "assertions.wait.timeout"},
		{"{interval: -1s}", "assertions.wait.interval"},
		{"{timeout: never}", "assertions.wait.timeout"},
		{"{retries: 3}", "assertions.wait.retries"},
	} {
		cfg := tempFile(t, "stepport.yaml", "assertions:\n  wait: "+tc.yaml+"\n")
		if err := New(WithConfig(cfg)).Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("wait: %s, expected %s, got %v", tc.yaml, tc.want, err)
		}
	}
	t.Setenv("STEPPORT_ASSERTIONS__WAIT__INTERVAL", "20ms")
	cfg := tempFile(t, "stepport.yaml", "assertions:\n  wait: {interval: 10ms, timeout: 45ms}\n")
	s := New(WithConfig(cfg), WithClock(func() time.Time { return time.Unix(0, 0) }),
		feature(t, "Scenario: observe\n  Then the latest amount arrives"))
	s.Use(extension{"ledger", func(r *Registry) error {
		r.Step(Step{ID: "ledger.wait", Pattern: "the latest amount arrives", Usage: "Observe the ledger.", Example: "the latest amount arrives"}, func(ctx context.Context, _ Arguments) error {
			sc, _ := FromContext(ctx)
			started := time.Now()
			reads := 0
			err := sc.Eventually(ctx, 0, func(context.Context) error {
				reads++
				// The application clock is frozen, even while observations advance.
				if !sc.Now().Equal(time.Unix(0, 0)) {
					return errors.New("scenario time changed")
				}
				return Pending(sc.Match(3, reads, MatchOptions{}))
			})
			if err != nil {
				return err
			}
			if reads != 3 || time.Since(started) != 40*time.Millisecond {
				return errors.New("unexpected interval")
			}
			started = time.Now()
			if err := sc.Consistently(ctx, 0, func(context.Context) error { return nil }); err != nil {
				return err
			}
			if time.Since(started) != 45*time.Millisecond {
				return errors.New("unexpected window")
			}
			return nil
		})
		return nil
	}})
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		if err := s.run(context.Background()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestWaitDeadlines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc := new(Scenario)
		start := time.Now()
		var times []time.Duration
		err := sc.Eventually(context.Background(), 0, func(ctx context.Context) error {
			times = append(times, time.Since(start))
			if len(times) == 1 {
				return Pending(errors.New("still missing"))
			}
			<-ctx.Done()
			return nil // Even a late success cannot extend the deadline.
		})
		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "still missing") ||
			len(times) != 2 || times[0] != 0 || times[1] != 50*time.Millisecond || time.Since(start) != 5*time.Second {
			t.Fatalf("unexpected reads %v, elapsed %s, error %v", times, time.Since(start), err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		sc := new(Scenario)
		sc.secrets = []string{"hidden-in-environment"}
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Millisecond)
		defer cancel()
		difference := errors.New("token: opaque-secret\n$.amount: expected 5, got 4 (hidden-in-environment)")
		reads := 0
		err := sc.Eventually(ctx, time.Second, func(context.Context) error {
			reads++
			if reads == 1 {
				return Pending(errors.New("obsolete difference"))
			}
			return Pending(difference)
		})
		if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, difference) || reads != 2 {
			t.Fatalf("expected two checks and a timeout, got %d, %v", reads, err)
		}
		checkWaitDiagnostic(t, err, "75ms", "2 checks", "$.amount: expected 5, got 4")
	})
}

func checkWaitDiagnostic(t *testing.T, err error, want ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("missing failure")
	}
	for _, text := range want {
		if !strings.Contains(err.Error(), text) {
			t.Errorf("expected %q in %v", text, err)
		}
	}
	for _, secret := range []string{"opaque-secret", "hidden-in-environment", "obsolete difference"} {
		for e := err; e != nil; e = errors.Unwrap(e) {
			if strings.Contains(fmt.Sprintf("%v %#v", e, e), secret) {
				t.Fatal("unsafe or stale diagnostic")
			}
		}
	}
}

func TestWaitStopsOnUnclassifiedErrors(t *testing.T) {
	sc := new(Scenario)
	for _, failure := range []error{
		errors.New("write failed"),
		fmt.Errorf("not a direct retry: %w", Pending(errors.New("transient"))),
		errors.Join(Pending(errors.New("transient")), errors.New("permanent")),
	} {
		calls := 0
		err := sc.Eventually(t.Context(), time.Second, func(context.Context) error { calls++; return failure })
		if !errors.Is(err, failure) || calls != 1 {
			t.Errorf("unexpected replay or error: %d, %v", calls, err)
		}
	}
	err := sc.Consistently(t.Context(), time.Second, func(context.Context) error {
		return Pending(errors.New("password: opaque-secret"))
	})
	checkWaitDiagnostic(t, err, "check 1", "[REDACTED]")
}

func TestWaitCancellation(t *testing.T) {
	sc := new(Scenario)
	for _, run := range []func(context.Context, time.Duration, func(context.Context) error) error{sc.Eventually, sc.Consistently} {
		called := 0
		check := func(context.Context) error { called++; return nil }
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if !errors.Is(run(ctx, 0, check), context.Canceled) || run(t.Context(), -time.Second, check) == nil ||
			run(t.Context(), time.Second, nil) == nil || called != 0 {
			t.Error("invalid or cancelled wait started a read")
		}

		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			start := time.Now()
			timer := time.AfterFunc(10*time.Millisecond, cancel)
			defer timer.Stop()
			err := run(ctx, time.Second, func(probe context.Context) error {
				<-probe.Done()
				return nil
			})
			if !errors.Is(err, context.Canceled) || time.Since(start) != 10*time.Millisecond {
				t.Errorf("in-flight cancellation: %v after %s", err, time.Since(start))
			}
		})
	}
}

func TestWindowRequiresFreshBoundedEvidence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc := new(Scenario)
		sc.assertions.Wait = waitConfig{Timeout: 100 * time.Millisecond, Interval: 20 * time.Millisecond}
		start := time.Now()
		reads := 0
		err := sc.Consistently(context.Background(), 50*time.Millisecond, func(ctx context.Context) error {
			reads++
			if reads == 1 {
				// Simulate a stale read that started before the window ended.
				<-time.After(80 * time.Millisecond)
				return nil
			}
			<-ctx.Done()
			return nil
		})
		if reads != 2 || !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 150*time.Millisecond {
			t.Errorf("got %d checks in %s: %v", reads, time.Since(start), err)
		}
	})
}
