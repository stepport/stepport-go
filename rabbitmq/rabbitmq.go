// Package rabbitmq observes AMQP 0-9-1 events and sends optional commands in Go suites.
package rabbitmq

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"time"

	"github.com/stepport/stepport-go"
)

// Config holds suite-owned connection details and finite budgets per observation.
// MaxWait limits each receipt or count window (zero defaults to 30 seconds).
// Body bytes are bounded separately from the total retained history.
type Config struct {
	URL                                        string
	SetupTimeout, CleanupTimeout, MaxWait      time.Duration
	MaxDeliveries, MaxBodyBytes, MaxTotalBytes int
}

// Binding names an event subscription. Key is the primary route. With an
// exact primary key, extra bindings can expose traffic on unexpected routes.
type Binding struct {
	Name, Exchange, Key string
	AdditionalKeys      []string
}

type extension struct {
	cfg      Config
	bindings []Binding
	open     func(context.Context, Config, Binding) (*observation, error)
}

// New registers read-only event steps. Validation and discovery never dial.
func New(cfg Config, bindings ...Binding) stepport.Extension {
	if cfg.MaxWait == 0 {
		cfg.MaxWait = 30 * time.Second
	}
	defs := slices.Clone(bindings)
	for i := range defs {
		defs[i].AdditionalKeys = slices.Clone(defs[i].AdditionalKeys)
	}
	return extension{cfg, defs, start}
}

func (extension) Name() string { return "rabbitmq" }

var namePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)

type observersKey struct{}
type observers map[string]*observation

func (e extension) Register(r *stepport.Registry) error {
	if err := validateConfig(e.cfg); err != nil {
		return err
	}
	if e.cfg.MaxWait <= 0 || e.cfg.MaxWait > time.Minute || len(e.bindings) == 0 {
		return errors.New("invalid RabbitMQ observation budget or missing binding")
	}
	bindings := map[string]Binding{}
	for _, b := range e.bindings {
		if _, ok := bindings[b.Name]; ok || !namePattern.MatchString(b.Name) {
			return errors.New("invalid or duplicate RabbitMQ observer name")
		}
		if err := validateBinding(b); err != nil {
			return err
		}
		bindings[b.Name] = b
	}
	r.Before(func(ctx context.Context) (context.Context, error) {
		return context.WithValue(ctx, observersKey{}, observers{}), nil
	})
	r.Step(stepport.Step{
		ID: "rabbitmq.observe", Pattern: "I start the RabbitMQ observer {string}",
		Example: `I start the RabbitMQ observer "authorizations"`,
		Usage:   "Bind a dedicated event queue and wait for its consumer before the action.",
	}, func(ctx context.Context, args stepport.Arguments) error {
		b, ok := bindings[args.Values[0]]
		if !ok || args.Table != nil || args.DocString != nil {
			return errors.New("expected a registered RabbitMQ observer name only")
		}
		active := ctx.Value(observersKey{}).(observers)
		if active[b.Name] != nil {
			return errors.New("RabbitMQ observer already started")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		o, err := e.open(ctx, e.cfg, b)
		if err != nil {
			return err
		}
		sc, _ := stepport.FromContext(ctx)
		sc.Cleanup(o.close)
		active[b.Name] = o
		return ctx.Err()
	})
	r.Step(stepport.Step{
		ID: "rabbitmq.match", Pattern: "the RabbitMQ observer {string} should receive an event matching {string} within {string}",
		Example: `the RabbitMQ observer "authorizations" should receive an event matching "rabbitmq/authorized.json" within "2s"`,
		Usage:   "Find a delivery matching the entire event fixture under one deadline.",
	}, func(ctx context.Context, args stepport.Arguments) error {
		o := ctx.Value(observersKey{}).(observers)[args.Values[0]]
		if o == nil {
			return errors.New("RabbitMQ observer is not running")
		}
		o.clearSelection()
		duration, err := time.ParseDuration(args.Values[2])
		if err != nil || duration <= 0 || duration > e.cfg.MaxWait || args.Table != nil || args.DocString != nil {
			return errors.New("expected a RabbitMQ event fixture and a valid bounded duration")
		}
		return receive(ctx, o, bindings[args.Values[0]], args.Values[1], duration)
	})
	registerCount(r, e.cfg, bindings)
	r.Step(stepport.Step{
		ID: "rabbitmq.capture", Pattern: "I save the RabbitMQ observer {string} field {string} as {string}",
		Example: `I save the RabbitMQ observer "authorizations" field "$.body.paymentId" as "eventPaymentId"`,
		Usage:   "Save one non-null field from this observer's uniquely verified delivery.",
	}, capture)
	return nil
}
