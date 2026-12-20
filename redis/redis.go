// Package redis checks scoped string records and their expiry on a Redis primary.
package redis

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/google/uuid"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/storage"
)

// Config registers one payment record on an isolated Redis 7+ primary.
// Addr is host:port on a trusted test network. Password belongs to payment_reader.
// RunID is the Playground run UUID. Sample BeforeCreate with Redis TIME before
// the first payment to check the full 60-second lifetime against the server clock.
type Config struct {
	Name, Addr, Password, RunID string
	BeforeCreate                time.Time
}

type extension struct {
	cfg  Config
	open connect
}

// New returns an opt-in extension. Registration never contacts Redis.
func New(cfg Config) stepport.Extension {
	return extension{cfg, func(ctx context.Context) (redis.Conn, error) {
		return redis.DialContext(ctx, "tcp", cfg.Addr,
			redis.DialUsername("payment_reader"), redis.DialPassword(cfg.Password))
	}}
}

func (extension) Name() string { return "redis" }

var (
	identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)
	hostname   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)
)

func validUUID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.String() == value
}

// Each scenario owns its first successful observation for every exact key.
type recordsKey struct{}
type record struct {
	id     string
	expiry int64
}

func validAddress(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	number, portErr := strconv.ParseUint(port, 10, 16)
	return err == nil && portErr == nil && number != 0 && (hostname.MatchString(host) || net.ParseIP(host) != nil)
}

func (e extension) Register(r *stepport.Registry) error {
	cfg := e.cfg
	if !validAddress(cfg.Addr) || cfg.Password == "" || !identifier.MatchString(cfg.Name) || !validUUID(cfg.RunID) || cfg.BeforeCreate.UnixMilli() <= 0 {
		return errors.New("invalid Redis reader configuration")
	}
	r.Before(func(ctx context.Context) (context.Context, error) {
		return context.WithValue(ctx, recordsKey{}, make(map[string]record)), nil
	})
	r.Step(stepport.Step{
		ID: "redis.record", Pattern: "the Redis record {string} for {string} should keep payment {string} and its expiry",
		Usage:   "Check the payment ID and fixed expiry using the named key and payment scenario variables.",
		Example: `the Redis record "paymentReplay" for "key" should keep payment "paymentId" and its expiry`,
	}, e.check)
	return nil
}

func (e extension) check(ctx context.Context, args stepport.Arguments) error {
	storage.Clear(ctx, "redis")
	if args.Values[0] != e.cfg.Name {
		return errors.New("unregistered Redis record")
	}
	sc, _ := stepport.FromContext(ctx)
	raw, _ := sc.Get(args.Values[1])
	value, _ := sc.Get(args.Values[2])
	key, _ := raw.(string)
	id, _ := value.(string)
	if args.Table != nil || args.DocString != nil || !validUUID(key) || !validUUID(id) {
		return fmt.Errorf("%s: invalid bindings", e.cfg.Name)
	}
	name := fmt.Sprintf("playground:%s:idempotency:%x", e.cfg.RunID, sha256.Sum256([]byte(key)))
	records := ctx.Value(recordsKey{}).(map[string]record)
	first, seen := records[name]
	if seen && first.id != id {
		return fmt.Errorf("%s: mismatch", e.cfg.Name)
	}
	expiry, err := read(ctx, e.open, name, id, e.cfg.BeforeCreate.UnixMilli(), first.expiry)
	if err != nil {
		return fmt.Errorf("%s: %w", e.cfg.Name, err)
	}
	if !seen {
		records[name] = record{id, expiry}
	}
	return nil
}
