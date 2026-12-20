package redis

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/storage"
)

const (
	present = `the Redis record "result" for "key" should be present`
	absent  = `the Redis record "result" for "key" should be absent`
	match   = `the Redis record "result" for "key" should match "count.json"`
	within  = ` within "120ms"`
	capture = `I save the Redis record "result" for "key" field "$.count" as "number"`
)

func waitConfig(t *testing.T) stepport.Option {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("STEPPORT_FIXTURES", dir)
	for file, data := range map[string]string{
		"stepport.yaml": "fixtures: .\n",
		"count.json":    `{"count":2}`,
		"broken.json":   `{"count":"#{private}"}`,
		"label.txt":     "blue",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return stepport.WithConfig(filepath.Join(dir, "stepport.yaml"))
}

// Each connection describes one complete attempt on the primary.
type replies []testConn

func sampleReply(data string, expiry int64) testConn {
	return testConn{response: transaction([]byte(data), expiry, 50002)}
}

func expectSnapshot(t *testing.T, d Record, want bool) func(context.Context) {
	return func(ctx context.Context) {
		got := storage.Capture(ctx, "redis", d.Name, "key:"+d.Prefix+keyID, "$", "probe") == nil
		if got != want {
			t.Errorf("record snapshot available before teardown = %t, want %t", got, want)
		}
	}
}

func (seq replies) reader(t *testing.T) connect {
	i := 0
	t.Cleanup(func() {
		if i != len(seq) {
			t.Errorf("expected %d reads, got %d", len(seq), i)
		}
		for _, c := range seq {
			if c.closed != 1 || len(c.commands) != 5 {
				t.Error("expected one closed transaction per attempt")
			}
		}
	})
	return func(context.Context) (redis.Conn, error) {
		if i >= len(seq) {
			t.Fatal("unexpected read")
		}
		if i > 0 && seq[i-1].closed != 1 {
			t.Fatal("previous attempt still open")
		}
		i++
		return &seq[i-1], nil
	}
}

func TestRecordWaits(t *testing.T) {
	cfg := waitConfig(t)
	found := sampleReply(`{"count":2}`, 170002)
	changed := sampleReply(`{"count":3}`, 170001)
	missing := sampleReply("", -2)
	corrupt := sampleReply("private", 170002)
	denied := testConn{response: transaction(redis.Error("NOPERM private"), -2, 50002)}
	failedClose := changed
	failedClose.closeErr = errors.New("private")
	const textStep = `the Redis record "result" for "key" should match "label.txt" within "120ms"`
	for _, tc := range []struct {
		name, step string
		reads      replies
		want       string
		elapsedMS  int
	}{
		{"already matched", match + within, replies{found}, "", 0},
		{"appears", present + within, replies{missing, found}, "", 50},
		{"disappears", absent + within, replies{found, missing}, "", 50},
		{"changes", match + within, replies{missing, changed, found}, "", 100},
		{"text", textStep, replies{sampleReply("red", 170002), sampleReply("blue", 170002)}, "", 50},
		{"missing timeout", present + within, replies{missing, missing, missing}, "120ms (3 checks)", 120},
		{"last complete difference", match + within, replies{missing, changed, changed}, "last difference: mismatch", 120},
		{"still present", absent + within, replies{found, found, found}, "last difference: present", 120},
		{"access denied", match + within, replies{missing, denied}, "unavailable", 50},
		{"malformed pending value", absent + within, replies{found, corrupt}, "invalidJSON", 50},
		{"invalid data", present + within, replies{missing, corrupt}, "invalidJSON", 50},
		{"expired", match + within, replies{missing, sampleReply("{}", 50002)}, "expired", 50},
		{"wrong TTL", match + within, replies{missing, sampleReply("{}", -1)}, "persistent", 50},
		{"truncated", present + within, replies{missing, {readErr: io.ErrUnexpectedEOF}}, "unavailable", 50},
		{"oversized", present + within, replies{missing, sampleReply(strings.Repeat("x", 33), 170002)}, "tooLarge", 50},
		{"cleanup on mismatch", match + within, replies{missing, failedClose}, "connection cleanup failed", 50},
		{"immediate unchanged", match, replies{changed}, "mismatch", 0},
		{"invalid expectation", strings.Replace(match, "count.json", "broken.json", 1) + within, nil, "invalid fixture", 0},
		{"invalid duration", present + ` within "0s"`, nil, "positive storage wait duration", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := exampleRecord()
				d.BeforeCreate = time.UnixMilli(50000)
				if tc.step == textStep {
					d.Format = Text
				}
				e := NewRecords(exampleReader(), d).(namedRecords)
				read := tc.reads.reader(t)
				e.open = func(ctx context.Context) (redis.Conn, error) {
					if len(ctx.Value(samplesKey{}).(samples)) != 0 {
						t.Fatal("pending attempt changed expiry history")
					}
					return read(ctx)
				}
				start := time.Now()
				probe := expectSnapshot(t, d, tc.want == "" && tc.step != absent+within)
				status, ctx, err := runScenario(t, t.Context(), e, "  Scenario: Wait\n    Then "+tc.step+"\n", probe, cfg)
				if (status == 0) != (tc.want == "") || (err == nil) != (tc.want == "") ||
					err != nil && (!strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private")) {
					t.Fatalf("expected %q, got %v", tc.want, err)
				}
				if elapsed := time.Since(start); elapsed != time.Duration(tc.elapsedMS)*time.Millisecond {
					t.Fatalf("got %v, want %dms", elapsed, tc.elapsedMS)
				}
				baseline := ctx.Value(samplesKey{}).(samples)
				if err == nil {
					if len(baseline) != 1 {
						t.Fatal("missing successful observation")
					}
				} else if len(baseline) != 0 {
					t.Fatal("failed wait changed history")
				}
			})
		})
	}
}

func TestRecordWaitDeadline(t *testing.T) {
	for _, tc := range []struct {
		name, within, want string
		elapsed            time.Duration
	}{
		{"cancelled", "2s", "context canceled", 75 * time.Millisecond},
		{"caller", "2s", "2 checks", 75 * time.Millisecond},
		{"wait", "120ms", "2 checks", 120 * time.Millisecond},
		{"read", "2s", "timeout", 1050 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				switch tc.name {
				case "cancelled":
					parent, cancel := context.WithCancel(ctx)
					defer cancel()
					time.AfterFunc(tc.elapsed, cancel)
					ctx = parent
				case "caller":
					parent, cancel := context.WithTimeout(ctx, tc.elapsed)
					defer cancel()
					ctx = parent
				}
				attempts := 0
				d := exampleRecord()
				e := NewRecords(exampleReader(), d).(namedRecords)
				e.open = func(read context.Context) (redis.Conn, error) {
					attempts++
					if attempts == 1 {
						return &testConn{response: transaction([]byte{}, -2, 50000)}, nil
					}
					<-read.Done()
					return nil, read.Err()
				}
				start := time.Now()
				status, _, err := runScenario(t, ctx, e, `  Scenario: Stop
    Then `+present+` within "`+tc.within+`"
`, expectSnapshot(t, d, false))
				if status == 0 || err == nil || !strings.Contains(err.Error(), tc.want) || attempts != 2 || time.Since(start) != tc.elapsed {
					t.Fatalf("got %v after %d reads in %s", err, attempts, time.Since(start))
				}
			})
		})
	}
}

type delayedCleanup struct {
	*testConn
	read context.Context
}

func (c delayedCleanup) Close() error {
	<-c.read.Done()
	return c.testConn.Close()
}

func TestCleanupMustCompleteBeforePublication(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := exampleRecord()
		d.TTL = 0
		e := NewRecords(exampleReader(), d).(namedRecords)
		c := sampleReply(`{"count":2}`, -1)
		e.open = func(read context.Context) (redis.Conn, error) {
			return delayedCleanup{&c, read}, nil
		}
		start := time.Now()
		status, ctx, err := runScenario(t, t.Context(), e, "  Scenario: Deadline\n    Then "+present+within+"\n", expectSnapshot(t, d, false))
		if status == 0 || err == nil || !strings.Contains(err.Error(), "120ms (1 check") ||
			time.Since(start) != 120*time.Millisecond || c.closed != 1 {
			t.Fatalf("expected timeout during cleanup, got %v", err)
		}
		if len(ctx.Value(samplesKey{}).(samples)) != 0 {
			t.Error("late cleanup published a baseline")
		}
	})
}

func TestCaptureVerifiedRecord(t *testing.T) {
	cfg := waitConfig(t)
	synctest.Test(t, func(t *testing.T) {
		d := exampleRecord()
		d.TTL = 0
		reader := exampleReader()
		reader.MaxBytes = 128
		e := NewRecords(reader, d).(namedRecords)
		e.open = replies{
			sampleReply(`{"count":1}`, -1),
			sampleReply(`{"count":2}`, -1),
			sampleReply(`{"count":9007199254740993.123456,"id":"${key}","value":null}`, -1),
		}.reader(t)
		body := `  Scenario: Reuse the verified record
    Then ` + match + within + `
    And ` + capture + `
    And ` + present + `
    And I save the Redis record "result" for "key" field "$.count" as "precise"
    And I save the Redis record "result" for "key" field "$.id" as "literal"
    And I save the Redis record "result" for "key" field "$.value" as "nullable"
`
		status, ctx, err := runScenario(t, t.Context(), e, body, expectSnapshot(t, d, true), cfg)
		if status != 0 || err != nil {
			t.Fatalf("capture failed: %v", err)
		}
		sc, _ := stepport.FromContext(ctx)
		for name, want := range map[string]any{
			"number": json.Number("2"), "precise": json.Number("9007199254740993.123456"),
			"literal": "${key}", "nullable": nil,
		} {
			if got, ok := sc.Get(name); !ok || got != want {
				t.Errorf("lost %s", name)
			}
		}
		if got, err := sc.Interpolate("${literal}"); err != nil || got != "${key}" {
			t.Fatal("capture was evaluated as a template")
		}
	})
}

func TestCaptureRejectsStaleOrAmbiguousRecord(t *testing.T) {
	found := sampleReply(`{"count":2,"id":"private"}`, -1)
	missing := sampleReply("", -2)
	failedClose := found
	failedClose.closeErr = errors.New("private")
	for _, tc := range []struct {
		name, body string
		reads      replies
		want       string
	}{
		{"no read", capture, nil, "no matching"},
		{"changed key", present + "\n    And I generate a UUID as \"key\"\n    And " + capture, replies{found}, "no matching"},
		{"other binding", present + "\n    And " + strings.Replace(capture, "key", "other", 1), replies{found}, "no matching"},
		{"later absence", present + "\n    And " + absent + "\n    And " + capture, replies{found, missing}, "no matching"},
		{"failed read", present + "\n    And " + present, replies{found, missing}, "missing"},
		{"cleanup", present + "\n    And " + present, replies{found, failedClose}, "cleanup failed"},
		{"timeout", present + "\n    And " + present + within, replies{found, missing, missing, missing}, "3 checks"},
		{"missing field", present + "\n    And " + strings.Replace(capture, "$.count", "$.missing", 1), replies{found}, "exactly one"},
		{"ambiguous", present + "\n    And " + strings.Replace(capture, "$.count", "$.*", 1), replies{found}, "exactly one"},
		{"other scenario", present + "\n  Scenario: Isolated\n    Then " + capture, replies{found}, "no matching"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := exampleRecord()
				d.TTL = 0
				if tc.name == "other binding" {
					// Two allowed bindings can deliberately address the same key.
					d.Key = func(string) string { return d.Prefix + keyID }
				}
				e := NewRecords(exampleReader(), d).(namedRecords)
				e.open = tc.reads.reader(t)
				var probe func(context.Context)
				if len(tc.reads) > 1 {
					probe = expectSnapshot(t, d, false)
				}
				status, ctx, err := runScenario(t, t.Context(), e, "  Scenario: Rejected\n    Then "+tc.body+"\n", probe)
				if status == 0 || err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") {
					t.Fatalf("unexpected result: %v", err)
				}
				sc, _ := stepport.FromContext(ctx)
				if got, ok := sc.Get("number"); !ok || got != 42 {
					t.Error("failed capture replaced destination")
				}
			})
		})
	}
}
