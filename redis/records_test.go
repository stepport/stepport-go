package redis

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/stepport/stepport-go"
)

func exampleReader() Reader {
	return Reader{Addr: "localhost:6379", Username: "cache-reader", Password: "private", MaxBytes: 32}
}

func exampleRecord() Record {
	return Record{Name: "result", Prefix: "store:run:", Bindings: []string{"key", "other"}, Format: JSON, TTL: 120 * time.Second}
}

func TestRecordRegistration(t *testing.T) {
	for _, change := range []func(*Reader, *Record){
		func(r *Reader, _ *Record) { r.Username = "" },
		func(r *Reader, _ *Record) { r.Password = "" },
		func(r *Reader, _ *Record) { r.Addr = "redis://private" },
		func(r *Reader, _ *Record) { r.MaxBytes = -1 },
		func(r *Reader, _ *Record) { r.MaxBytes = 1<<20 + 1 },
		func(_ *Reader, d *Record) { d.Prefix = "" },
		func(_ *Reader, d *Record) { d.Prefix = "run:*:" },
		func(_ *Reader, d *Record) { d.Prefix = "run" },
		func(_ *Reader, d *Record) { d.Name = "private name" },
		func(_ *Reader, d *Record) { d.Bindings = nil },
		func(_ *Reader, d *Record) { d.Bindings = []string{"key", "key"} },
		func(_ *Reader, d *Record) { d.Bindings = []string{"*"} },
		func(_ *Reader, d *Record) { d.Format = "hash" },
		func(_ *Reader, d *Record) { d.TTL = -time.Second },
		func(_ *Reader, d *Record) { d.TTL = time.Microsecond },
		func(_ *Reader, d *Record) { d.BeforeCreate = time.Unix(0, 0) },
		func(r *Reader, d *Record) { cfg := config(); r.Replay = &cfg; d.Name = cfg.Name },
	} {
		r, d := exampleReader(), exampleRecord()
		change(&r, &d)
		s := stepport.New()
		s.Use(NewRecords(r, d))
		if err := s.Validate(); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("expected redacted registration failure")
		}
	}
	for _, defs := range [][]Record{nil, {exampleRecord(), exampleRecord()}} {
		s := stepport.New()
		s.Use(NewRecords(exampleReader(), defs...))
		if s.Validate() == nil {
			t.Fatal("empty or duplicate definitions")
		}
	}
}

func TestRecordScope(t *testing.T) {
	const present = `the Redis record "result" for "key" should be present`
	for _, tc := range []struct{ step, built string }{
		{strings.Replace(present, "result", "private", 1), ""},
		{strings.Replace(present, "key", "bad", 1), ""},
		{strings.Replace(present, "key", "number", 1), ""},
		{strings.Replace(present, "key", "missing", 1), ""},
		{present, "store:run2:private"},
		{present, "store:run:private:other"},
		{present, "store:run:*"},
		{present, "panic"},
		{present + "\n      | private |", ""},
		{strings.Replace(present, "be present", `match "private.txt"`, 1), ""},
	} {
		d := exampleRecord()
		d.Bindings = append(d.Bindings, "number", "missing")
		if tc.built != "" {
			d.Key = func(string) string { return tc.built }
		}
		if tc.built == "panic" {
			d.Key = func(string) string { panic("private") }
		}
		ext := NewRecords(exampleReader(), d).(namedRecords)
		ext.open = func(context.Context) (redis.Conn, error) {
			t.Error("invalid request reached Redis")
			return nil, errors.New("private")
		}
		status, err := runExtension(t, ext, "  Scenario: Invalid request\n    Then "+tc.step+"\n")
		if status == 0 || err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("expected safe rejection")
		}
	}
}

func TestRecordVectors(t *testing.T) {
	var cases []struct {
		Name, Value, Outcome                         string
		Format                                       Format
		TTLMS, BeforeMS, FirstMS, NowMS, ExpiresAtMS int64
		Absent                                       bool
	}
	file, err := os.Open("../spec/redis-records.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cases); err != nil || len(cases) < 22 || decoder.Decode(new(any)) != io.EOF {
		t.Fatalf("invalid record cases: %v", err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			d := exampleRecord()
			d.TTL = time.Duration(tc.TTLMS) * time.Millisecond
			d.Format = tc.Format
			const key = "store:run:A"
			id := identity{d.Name, key}
			first := baseline{tc.BeforeMS, tc.FirstMS}
			history := samples{id: first}
			ctx := context.WithValue(t.Context(), samplesKey{}, history)
			c := &testConn{response: transaction([]byte(tc.Value), tc.ExpiresAtMS, tc.NowMS)}
			e := NewRecords(exampleReader(), d).(namedRecords)
			e.open = func(context.Context) (redis.Conn, error) { return c, nil }
			called := false
			err := e.verify(ctx, d, key, requirement{absent: tc.Absent, save: func(actual any) error {
				called = true
				if tc.Value == "null" && actual != nil || tc.Value == "" && actual != "" {
					t.Fatal("lost null or empty text")
				}
				return nil
			}})
			got := "pass"
			if err != nil {
				got = err.Error()
			}
			if got != tc.Outcome || called != (got == "pass" && !tc.Absent) {
				t.Fatalf("got %s, want %s", got, tc.Outcome)
			}
			if err != nil && history[id] != first {
				t.Fatal("failed read changed baseline")
			}
			want := [][]any{{"MULTI"}, {"GETRANGE", key, 0, 32}, {"PEXPIRETIME", key}, {"TIME"}, {"EXEC"}}
			if c.closed != 1 || !reflect.DeepEqual(c.commands, want) {
				t.Fatal("expected a single bounded transaction")
			}
		})
	}
}

func TestRecordHistory(t *testing.T) {
	d := exampleRecord()
	e := NewRecords(exampleReader(), d).(namedRecords)
	// Mutating the caller's slice after registration must have no effect.
	d.Bindings[0] = "private"
	conns := []*testConn{
		{response: transaction([]byte{}, -2, 50000)},
		{response: transaction([]byte("{}"), 170001, 50001)},
		{response: transaction([]byte{}, -2, 50002)},
		{response: transaction([]byte("{}"), 170002, 50003)},
		{response: transaction([]byte("{}"), 170001, 50004)},
		{response: transaction([]byte{}, -2, 50005)},
		{response: transaction([]byte("{}"), 170005, 50006)},
	}
	n := 0
	e.open = func(context.Context) (redis.Conn, error) { n++; return conns[n-1], nil }
	status, err := runExtension(t, e, `
  Scenario: Two independent deadlines
    Given the Redis record "result" for "key" should be absent
    Then the Redis record "result" for "key" should be present
    Given the Redis record "result" for "other" should be absent
    Then the Redis record "result" for "other" should be present
    And the Redis record "result" for "key" should be present
  Scenario: A new deadline for the first key
    Given the Redis record "result" for "key" should be absent
    Then the Redis record "result" for "key" should be present
`)
	if status != 0 || err != nil || n != len(conns) {
		t.Fatalf("unexpected scenario result %d after %d reads: %v", status, n, err)
	}
}

func TestRecordFailuresNeverEstablishExpiry(t *testing.T) {
	d := exampleRecord()
	d.BeforeCreate = time.UnixMilli(50000)
	e := NewRecords(exampleReader(), d).(namedRecords)
	history := make(samples)
	ctx := context.WithValue(t.Context(), samplesKey{}, history)
	good := transaction([]byte("{}"), 170001, 50001)
	for _, tc := range []struct {
		conn   *testConn
		want   string
		absent bool
	}{
		{&testConn{response: good, readErr: io.ErrUnexpectedEOF}, "unavailable", false},
		{&testConn{response: good, readErr: context.Canceled}, "cancelled", false},
		{&testConn{response: good, closeErr: errors.New("private")}, "connection cleanup failed", false},
		{&testConn{response: good}, "mismatch", false},
		{&testConn{response: transaction(nil, -2, 50001)}, "unavailable", true},
		{&testConn{response: transaction(redis.Error("NOPERM private"), -2, 50001)}, "unavailable", true},
		{&testConn{response: transaction([]byte("private"), -2, 50001)}, "unavailable", true},
		{&testConn{response: transaction(redis.Error("WRONGTYPE private"), -1, 50001)}, "wrongType", false},
		{&testConn{response: transaction(make([]byte, 33), 170001, 50001)}, "tooLarge", false},
		{&testConn{response: transaction([]byte("private"), 170001, 50001)}, "invalidJSON", false},
		{&testConn{response: transaction([]byte("{}"), 170001, 49948)}, "clockReversed", false},
	} {
		e.open = func(context.Context) (redis.Conn, error) { return tc.conn, nil }
		goal := requirement{absent: tc.absent}
		if tc.want == "mismatch" {
			goal.match = func(any) (bool, error) { return false, nil }
		}
		err := e.verify(ctx, d, "private", goal)
		if err == nil || err.Error() != tc.want || tc.conn.closed != 1 || len(history) != 0 {
			t.Fatalf("want %s with no baseline, got %v", tc.want, err)
		}
	}
	for i, name := range []string{"result", "other"} {
		d.Name = name
		e.open = func(context.Context) (redis.Conn, error) {
			return &testConn{response: transaction([]byte("{}"), 170002+int64(i), 50005)}, nil
		}
		if err := e.verify(ctx, d, "private", requirement{}); err != nil {
			t.Fatal(err)
		}
	}
	if len(history) != 2 {
		t.Fatal("records sharing a key require separate samples")
	}
}

func TestRecordLimits(t *testing.T) {
	if _, err := (sample{data: []byte{255}}).value(Text); err == nil || err.Error() != "invalidText" {
		t.Fatal("invalid UTF-8")
	}
	if _, err := decode(transaction(make([]byte, 32), -1, 50001)[4], 32); err != nil {
		t.Fatal("inclusive byte limit")
	}
}
