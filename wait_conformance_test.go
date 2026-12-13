package stepport

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type waitVector struct {
	Name, Mode             string
	DurationMs, IntervalMs int
	CancelAtMs             *int
	Reads                  []struct {
		AtMs           int
		Result, Detail string
	}
	Outcome           string
	ElapsedMs         int
	Contains          string
	ForbiddenInOutput []string
}

func TestWaitContract(t *testing.T) {
	var cases []waitVector
	readVectors(t, "waits.json", &cases)
	if len(cases) == 0 {
		t.Fatal("missing wait cases")
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) { synctest.Test(t, tc.run) })
	}
}

func (tc waitVector) run(t *testing.T) {
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	sc := newScenario(time.Now, nil)
	sc.assertions.Wait = waitConfig{Interval: ms(tc.IntervalMs), Timeout: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if tc.CancelAtMs != nil {
		timer := time.AfterFunc(ms(*tc.CancelAtMs), cancel)
		defer timer.Stop()
	}

	// The script records the exact start of every instantaneous read.
	// No StepPort matcher or clock is used as the oracle.
	start := time.Now()
	reads := 0
	var failure error
	check := func(context.Context) error {
		if reads >= len(tc.Reads) {
			t.Fatalf("unexpected extra read at %v", time.Since(start))
		}
		r := tc.Reads[reads]
		reads++
		if got := time.Since(start); got != ms(r.AtMs) {
			t.Fatalf("read %d at %v, want %v", reads, got, ms(r.AtMs))
		}
		switch r.Result {
		case "ok":
			return nil
		case "pending":
			return Pending(errors.New(r.Detail))
		case "failed":
			failure = errors.New(r.Detail)
			return failure
		default:
			t.Fatalf("unknown read result %q", r.Result)
		}
		return nil
	}
	var err error
	switch tc.Mode {
	case "eventually":
		err = sc.Eventually(ctx, ms(tc.DurationMs), check)
	case "consistently":
		err = sc.Consistently(ctx, ms(tc.DurationMs), check)
	default:
		t.Fatalf("unknown wait mode %q", tc.Mode)
	}
	if got := time.Since(start); got != ms(tc.ElapsedMs) || reads != len(tc.Reads) {
		t.Errorf("got %d reads in %v, want %d in %v", reads, got, len(tc.Reads), ms(tc.ElapsedMs))
	}

	var want error
	switch tc.Outcome {
	case "success":
	case "cancelled":
		want = context.Canceled
	case "timeout":
		want = context.DeadlineExceeded
	case "failure":
		if failure == nil {
			t.Fatal("missing terminal observation")
		}
		want = failure
	default:
		t.Fatalf("unknown outcome %q", tc.Outcome)
	}
	if !errors.Is(err, want) {
		t.Errorf("expected %s, got %v", tc.Outcome, err)
	}
	if err != nil {
		if !strings.Contains(err.Error(), tc.Contains) {
			t.Errorf("expected diagnostic containing %q", tc.Contains)
		}
		for _, secret := range tc.ForbiddenInOutput {
			if strings.Contains(err.Error(), secret) {
				t.Fatal("diagnostic disclosed sensitive data")
			}
		}
	}
}
