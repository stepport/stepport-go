package httpmock

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
)

// Every spelling starts from the same history on a fresh clock. The observer
// cannot modify the application or poll past the last supplied sample.
func TestHTTPCountEquivalence(t *testing.T) {
	var spec struct {
		Counts []struct {
			Name    string
			Samples []int
			Checks  []struct {
				Suffix, Failure string
				Reads, StopMS   int
			}
		}
	}
	data, err := os.ReadFile("../spec/http-equivalence.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	if len(spec.Counts) == 0 {
		t.Fatal("missing count cases")
	}
	for _, tc := range spec.Counts {
		if len(tc.Checks) < 2 {
			t.Fatalf("%s: expected at least two comparisons", tc.Name)
		}
		for _, check := range tc.Checks {
			t.Run(tc.Name+"/"+check.Suffix, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					start := time.Now()
					reads := 0
					read := func(ctx context.Context) ([]recordedRequest, error) {
						if reads >= len(tc.Samples) || ctx.Err() != nil {
							t.Fatal("unexpected journal read")
						}
						count := tc.Samples[reads]
						reads++
						if count == -1 {
							return nil, errTransientJournal
						}
						calls := make([]recordedRequest, count)
						for i := range calls {
							calls[i].ID = fmt.Sprintf("PRIVATE-%d", i)
						}
						return calls, nil
					}
					runWaitStep(t, t.Context(), read, check.Suffix, check.Failure)
					if reads != check.Reads || time.Since(start) != time.Duration(check.StopMS)*time.Millisecond {
						t.Fatalf("got %d reads in %s, expected %d in %dms", reads, time.Since(start), check.Reads, check.StopMS)
					}
				})
			})
		}
	}
}

// Verify equal units do not make two sources interchangeable. Both events
// are complete, but only the first has a known (empty) request capture.
func TestHTTPProviderEquivalence(t *testing.T) {
	j := &pilotJournal{events: []recordedAttempt{
		{start: 1000, end: 1123, timed: true, status: 503, requestBytesKnown: true},
		{start: 1159, end: 1279, timed: true, status: 200},
	}}
	ctx := context.WithValue(t.Context(), activeKey{}, activeMocks{"probe": j})
	for _, tc := range []struct {
		check          attemptCheck
		attempt, limit string
		category       diagnostic.Category
	}{
		{attemptSize, "1", "0", ""},
		{attemptSize, "2", "0", diagnostic.Unavailable},
		{serviceMaximum, "1", "123ms", ""},
		{spacingMaximum, "2", "123ms", diagnostic.Mismatch},
		{spacingMaximum, "2", "159ms", ""},
		{spacingMinimum, "2", "159ms", ""},
		{spacingMinimum, "1", "0ms", diagnostic.Selection},
		{serviceMaximum, "3", "159ms", diagnostic.Selection},
	} {
		j.reads = 0
		err := tc.check.check(ctx, stepport.Arguments{Values: []string{"probe", tc.attempt, tc.limit}})
		if j.reads != 1 || (err == nil) != (tc.category == "") || diagnostic.From(err).Category != tc.category {
			t.Errorf("check %d on attempt %s, limit %s: %v, %d reads", tc.check, tc.attempt, tc.limit, err, j.reads)
		}
	}
}
