package redis

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/storage"
)

// Reader connects to a scoped Redis 7+ primary on a trusted test network.
// MaxBytes defaults to 64 KiB and cannot exceed 1 MiB. Replay optionally
// registers the original payment step with its own reader in the same suite.
type Reader struct {
	Addr, Username, Password string
	MaxBytes                 int
	Replay                   *Config
}

// Format describes the contents of a Redis string.
type Format string

const (
	Text Format = "text"
	JSON Format = "json"
)

// Record binds a name to an exact key. Prefix ends in a colon. Bindings lists
// the allowed scenario variable names. Key, if set, must be a deterministic
// function of the variable's string value and return a key in Prefix.
// The default key is Prefix + value. Both value and suffix are single segments.
//
// TTL is a whole number of milliseconds. Zero requires persistence. For a
// positive TTL, check absence just before creation or supply a Redis TIME
// sample in BeforeCreate. Later reads must retain the first absolute expiry.
type Record struct {
	Name, Prefix string
	Bindings     []string
	Key          func(string) string
	Format       Format
	TTL          time.Duration
	BeforeCreate time.Time
}

type namedRecords struct {
	reader      Reader
	definitions []Record
	open        connect
}

// NewRecords registers named read-only checks, bounded waits and capture
// from the latest verified value. Registration does not contact Redis.
func NewRecords(reader Reader, records ...Record) stepport.Extension {
	if reader.MaxBytes == 0 {
		reader.MaxBytes = 64 << 10
	}
	if reader.Replay != nil {
		cfg := *reader.Replay
		reader.Replay = &cfg
	}
	defs := slices.Clone(records)
	for i := range defs {
		defs[i].Bindings = slices.Clone(defs[i].Bindings)
	}
	return namedRecords{reader, defs, func(ctx context.Context) (redis.Conn, error) {
		return redis.DialContext(ctx, "tcp", reader.Addr,
			redis.DialUsername(reader.Username), redis.DialPassword(reader.Password))
	}}
}

func (namedRecords) Name() string { return "redis" }

var (
	prefixPattern = regexp.MustCompile(`^([A-Za-z0-9_.-]+:)+$`)
	segment       = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
)

func (d Record) valid() bool {
	if !identifier.MatchString(d.Name) || len(d.Prefix) > 256 || !prefixPattern.MatchString(d.Prefix) ||
		len(d.Bindings) == 0 || (d.Format != JSON && d.Format != Text) ||
		d.TTL < 0 || d.TTL%time.Millisecond != 0 ||
		(!d.BeforeCreate.IsZero() && (d.TTL == 0 || d.BeforeCreate.UnixMilli() <= 0)) {
		return false
	}
	for i, name := range d.Bindings {
		if !identifier.MatchString(name) || slices.Contains(d.Bindings[:i], name) {
			return false
		}
	}
	return true
}

type samplesKey struct{}
type identity struct{ record, key string }
type samples map[identity]baseline

func (e namedRecords) Register(r *stepport.Registry) error {
	reader := e.reader
	if !validAddress(reader.Addr) || !segment.MatchString(reader.Username) || reader.Password == "" ||
		reader.MaxBytes < 1 || reader.MaxBytes > 1<<20 || len(e.definitions) == 0 {
		return errors.New("invalid Redis reader configuration")
	}
	if reader.Replay != nil {
		if err := New(*reader.Replay).Register(r); err != nil {
			return err
		}
	}
	defs := make(map[string]Record, len(e.definitions))
	for _, d := range e.definitions {
		if !d.valid() || defs[d.Name].Name != "" || (reader.Replay != nil && reader.Replay.Name == d.Name) {
			return errors.New("invalid or duplicate Redis record")
		}
		defs[d.Name] = d
	}
	r.Before(func(ctx context.Context) (context.Context, error) {
		return context.WithValue(ctx, samplesKey{}, make(samples)), nil
	})
	storage.Register(r, "redis")
	for _, step := range []stepport.Step{
		{
			ID: "redis.absent", Pattern: "the Redis record {string} for {string} should be absent",
			Usage:   "Confirm absence now and record Redis time before creation.",
			Example: `the Redis record "reportResult" for "reportId" should be absent`,
		},
		{
			ID: "redis.present", Pattern: "the Redis record {string} for {string} should be present",
			Usage:   "Check presence, representation and the registered expiry policy.",
			Example: `the Redis record "reportResult" for "reportId" should be present`,
		},
		{
			ID: "redis.match", Pattern: "the Redis record {string} for {string} should match {string}",
			Usage:   "Compare a text or JSON fixture and check the registered expiry policy.",
			Example: `the Redis record "reportResult" for "reportId" should match "redis/report.json"`,
		},
		{
			ID: "redis.waitAbsent", Pattern: "the Redis record {string} for {string} should be absent within {string}",
			Usage:   "Wait for one complete observation of an absent key.",
			Example: `the Redis record "reportResult" for "reportId" should be absent within "3s"`,
		},
		{
			ID: "redis.waitPresent", Pattern: "the Redis record {string} for {string} should be present within {string}",
			Usage:   "Wait for a valid value with the registered expiry policy.",
			Example: `the Redis record "reportResult" for "reportId" should be present within "3s"`,
		},
		{
			ID: "redis.waitMatch", Pattern: "the Redis record {string} for {string} should match {string} within {string}",
			Usage:   "Wait for a valid record matching a text or JSON fixture.",
			Example: `the Redis record "reportResult" for "reportId" should match "redis/report.json" within "3s"`,
		},
		{
			ID: "redis.capture", Pattern: "I save the Redis record {string} for {string} field {string} as {string}",
			Usage:   "Copy one JSONPath selection from the last verified value without another read.",
			Example: `I save the Redis record "reportResult" for "reportId" field "$.id" as "cachedReportId"`,
		},
	} {
		r.Step(step, func(ctx context.Context, args stepport.Arguments) error {
			if step.ID != "redis.capture" {
				storage.Clear(ctx, "redis")
			}
			d, ok := defs[args.Values[0]]
			if !ok {
				return errors.New("unregistered Redis record")
			}
			if err := e.check(ctx, d, step.ID, args); err != nil {
				return fmt.Errorf("%s: %w", d.Name, err)
			}
			return nil
		})
	}
	return nil
}

func (d Record) key(sc *stepport.Scenario, binding string) (string, bool) {
	if !slices.Contains(d.Bindings, binding) {
		return "", false
	}
	raw, _ := sc.Get(binding)
	value, ok := raw.(string)
	if !ok || !segment.MatchString(value) {
		return "", false
	}
	key := d.Prefix + value
	if d.Key != nil {
		key = d.buildKey(value)
	}
	suffix, scoped := strings.CutPrefix(key, d.Prefix)
	return key, scoped && segment.MatchString(suffix)
}

// A user-defined builder may panic with the entire binding or raw key.
// An empty key fails the same scope check as any other invalid result.
func (d Record) buildKey(value string) (key string) {
	defer func() {
		if recover() != nil {
			key = ""
		}
	}()
	return d.Key(value)
}

func (e namedRecords) check(ctx context.Context, d Record, operation string, args stepport.Arguments) error {
	sc, _ := stepport.FromContext(ctx)
	binding := args.Values[1]
	key, valid := d.key(sc, binding)
	if !valid || args.Table != nil || args.DocString != nil {
		return errors.New("invalid bindings")
	}
	if operation == "redis.capture" {
		return storage.Capture(ctx, "redis", d.Name, binding+":"+key, args.Values[2], args.Values[3])
	}
	goal := requirement{absent: operation == "redis.absent" || operation == "redis.waitAbsent"}
	if strings.HasPrefix(operation, "redis.wait") {
		goal.within = args.Values[len(args.Values)-1]
	}
	if operation == "redis.match" || operation == "redis.waitMatch" {
		fixtureName := args.Values[2]
		ext := strings.ToLower(path.Ext(fixtureName))
		if (d.Format == Text && ext != ".text" && ext != ".txt") ||
			(d.Format == JSON && ext != ".json" && ext != ".yaml" && ext != ".yml") {
			return errors.New("invalid fixture format")
		}
		match, err := sc.PrepareFixture(fixtureName)
		if err != nil {
			return errors.New("invalid fixture")
		}
		goal.match = match
	}
	goal.save = func(value any) error {
		return storage.Save(ctx, "redis", d.Name, binding+":"+key, value)
	}
	return e.verify(ctx, d, key, goal)
}

type requirement struct {
	absent bool
	within string
	match  func(any) (bool, error)
	save   func(any) error
}

func (e namedRecords) verify(ctx context.Context, d Record, key string, goal requirement) error {
	id := identity{d.Name, key}
	history := ctx.Value(samplesKey{}).(samples)
	var next baseline
	var value any
	check := func(ctx context.Context) error {
		next = history[id]
		err := observe(ctx, e.open, key, e.reader.MaxBytes, func(reply any) error {
			s, err := decode(reply, e.reader.MaxBytes)
			if err != nil {
				return err
			}
			value, err = goal.evaluate(d, &next, s)
			return err
		})
		// Classify only after Close. A joined cleanup error makes even
		// an otherwise retryable difference terminal.
		if _, pending := err.(difference); pending && goal.within != "" {
			return stepport.Pending(err)
		}
		return err
	}
	var err error
	if goal.within != "" {
		err = storage.Wait(ctx, goal.within, check)
	} else {
		err = check(ctx)
	}
	if err != nil {
		return err
	}
	if !goal.absent && goal.save != nil {
		if err := goal.save(value); err != nil {
			return err
		}
	}
	history[id] = next
	return nil
}
