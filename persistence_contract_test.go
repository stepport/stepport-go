package stepport

import (
	"encoding/json"
	"reflect"
	"testing"
	"testing/synctest"
	"time"
)

// These examples exercise the proposed observations against the existing core.
// They neither register new steps nor require a storage driver.
func TestPersistenceReview(t *testing.T) {
	var review struct {
		Status string
		Report struct {
			RunID, ReportID, Key   string
			BeforeReleaseMs, TTLMs int64
			SubmittedCount         json.Number
			Reads                  []reportSample
		}
		History struct {
			CustomerID string
			Rows       map[string]map[string]any
			Reads      []historySample
		}
		Waits []waitVector
	}
	readVectors(t, "persistence-review.json", &review)
	r, h := review.Report, review.History
	if review.Status != "proposal" || r.ReportID == "" || r.RunID == "" ||
		r.Key != "playground:"+r.RunID+":reports:"+r.ReportID ||
		r.TTLMs != 120000 || r.SubmittedCount != "2" || r.BeforeReleaseMs <= 0 {
		t.Fatal("expected a scoped report with the submission count and a two-minute lifetime")
	}
	t.Run("report", func(t *testing.T) {
		// Keep the ordered series together even when filtering subtests.
		deadlines := make(map[string]int64)
		want := map[string]any{"id": r.ReportID, "status": "COMPLETED", "count": r.SubmittedCount}
		seen := make(map[string]bool)
		for _, sample := range r.Reads {
			if sample.Scenario == "" {
				t.Fatal("missing scenario")
			}
			got := sample.compare(t, want, r.BeforeReleaseMs, r.TTLMs, deadlines[sample.Scenario])
			if got != sample.Outcome {
				t.Fatalf("%s: got %s, want %s", sample.Name, got, sample.Outcome)
			}
			if got == "match" && !sample.ExpectAbsent {
				deadlines[sample.Scenario] = sample.ExpiresAtMs
			}
			seen[got] = true
		}
		if deadlines["A"] == 0 || deadlines["B"] == 0 || deadlines["A"] == deadlines["B"] ||
			!seen["missing"] || !seen["mismatch"] || !seen["changedExpiry"] || !seen["unavailable"] {
			t.Fatal("missing report isolation or failure controls")
		}
	})

	sc := newScenario(time.Now, nil)
	sc.fixtures = "acceptance/fixtures"
	if err := sc.Set("customerId", h.CustomerID); err != nil {
		t.Fatal(err)
	}
	if err := sc.MatchFixture("responses/payment-created.json", h.Rows["A"]); err != nil {
		t.Fatal(err)
	}
	decline := map[string]any{"id": "#{uuid}", "customerId": h.CustomerID,
		"amount": json.Number("9999"), "currency": "BRL", "status": "DECLINED"}
	if err := sc.Match(decline, h.Rows["B"], MatchOptions{}); err != nil || h.Rows["A"]["id"] == h.Rows["B"]["id"] {
		t.Fatal("expected a distinct stored decline for the same customer")
	}
	for _, sample := range h.Reads {
		t.Run("history/"+sample.Name, func(t *testing.T) {
			if got := sample.compare(t, sc, h.Rows); got != sample.Outcome {
				t.Fatalf("got %s, want %s", got, sample.Outcome)
			}
		})
	}
	if len(h.Reads) == 0 || len(review.Waits) == 0 {
		t.Fatal("missing history or bounded wait cases")
	}
	for _, wait := range review.Waits {
		t.Run("wait/"+wait.Name, func(t *testing.T) { synctest.Test(t, wait.run) })
	}
}

type reportSample struct {
	Name, Scenario, Error, Outcome string
	ExpectAbsent, Missing          bool
	Value                          map[string]any
	NowMs, ExpiresAtMs             int64
}

func (s reportSample) compare(t *testing.T, want map[string]any, before, ttl, previous int64) string {
	t.Helper()
	switch {
	case s.Error == "denied":
		return "unavailable"
	case s.Error != "":
		t.Fatal("unknown report read error")
	case s.NowMs <= 0:
		return "unavailable"
	case s.Missing:
		if s.Value != nil || s.ExpiresAtMs != -2 {
			return "unavailable"
		}
		if s.ExpectAbsent {
			return "match"
		}
		return "missing"
	case s.Value == nil || s.ExpiresAtMs == -2 || s.NowMs < before:
		return "unavailable"
	case s.ExpectAbsent || !reflect.DeepEqual(want, s.Value):
		return "mismatch"
	case s.ExpiresAtMs <= s.NowMs || s.ExpiresAtMs-s.NowMs > ttl || s.ExpiresAtMs-before < ttl:
		return "invalidTTL"
	case previous != 0 && s.ExpiresAtMs != previous:
		return "changedExpiry"
	}

	// A selector reads the validated snapshot. A capture keeps its JSON type.
	sc := newScenario(time.Now, nil)
	values, err := JSONPath(s.Value, "$.count")
	if err != nil || len(values) != 1 || sc.Set("count", values[0]) != nil {
		t.Fatal("expected one captured count")
	}
	if v, ok := sc.Get("count"); !ok || v != want["count"] {
		t.Fatal("capture changed the count or its type")
	}
	return "match"
}

type historySample struct {
	Name, Error, Outcome string
	Expected, Actual     []string
	Unordered            bool
}

func (s historySample) compare(t *testing.T, sc *Scenario, rows map[string]map[string]any) string {
	t.Helper()
	if s.Error == "stream" || s.Error == "denied" {
		return "unavailable"
	}
	if s.Error != "" || s.Expected == nil || s.Actual == nil {
		t.Fatal("expected complete results or a known read error")
	}
	expand := func(ids []string) []any {
		result := make([]any, len(ids))
		for i, id := range ids {
			if rows[id] == nil {
				t.Fatal("unknown creation row")
			}
			result[i] = rows[id]
		}
		return result
	}
	opts := MatchOptions{Literal: true, UnorderedArrays: s.Unordered}
	if err := sc.Match(expand(s.Expected), expand(s.Actual), opts); err != nil {
		return "mismatch"
	}
	return "match"
}
