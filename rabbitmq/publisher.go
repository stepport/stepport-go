package rabbitmq

import (
	"context"
	"errors"
	"slices"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stepport/stepport-go"
)

// PublisherConfig gives the sender its own credentials and finite budgets.
// Timeout includes template rendering, connection setup, dispatch and confirmation.
// MaxBodyBytes limits the serialized JSON body of one command.
type PublisherConfig struct {
	URL                     string
	Timeout, CleanupTimeout time.Duration
	MaxBodyBytes            int
}

// Destination names a pre-provisioned command route. The exchange must
// include a dot-separated "commands" segment and the key must be exact.
type Destination struct {
	Name, Exchange, Key string
}

// Publisher registers the explicit send action, optionally with an observer.
// Construct it with NewPublisher. Each action owns its own connection.
type Publisher struct {
	cfg          PublisherConfig
	destinations []Destination
	observer     stepport.Extension
	open         func(context.Context, string) (*publication, error)
}

// NewPublisher enables only the command step. Registration never dials.
func NewPublisher(cfg PublisherConfig, destinations ...Destination) Publisher {
	return Publisher{cfg: cfg, destinations: slices.Clone(destinations), open: openPublication}
}

// WithObserver returns one extension containing both capabilities. The
// observer retains its separate connection, credentials and route restrictions.
func (p Publisher) WithObserver(cfg Config, bindings ...Binding) stepport.Extension {
	p.observer = New(cfg, bindings...)
	return p
}

// Name identifies the shared RabbitMQ catalogue.
func (Publisher) Name() string { return "rabbitmq" }

// Register validates the destinations and installs the selected steps.
func (p Publisher) Register(r *stepport.Registry) error {
	c := p.cfg
	if !validURL(c.URL) || c.Timeout <= 0 || c.Timeout > time.Minute ||
		c.CleanupTimeout <= 0 || c.CleanupTimeout > time.Minute ||
		c.MaxBodyBytes < 2 || c.MaxBodyBytes > 16<<20 || len(p.destinations) == 0 {
		return errors.New("invalid RabbitMQ publisher configuration")
	}
	targets := make(map[string]Destination, len(p.destinations))
	for _, d := range p.destinations {
		if _, found := targets[d.Name]; found || !namePattern.MatchString(d.Name) ||
			!validRoute(d.Exchange, true) || !commandExchange(d.Exchange) || !validRoute(d.Key, true) {
			return errors.New("invalid or duplicate RabbitMQ command destination")
		}
		targets[d.Name] = d
	}
	if p.observer != nil {
		if err := p.observer.Register(r); err != nil {
			return err
		}
	}
	r.Step(stepport.Step{
		ID: "rabbitmq.send", Pattern: "I send a RabbitMQ command to {string} using {string}",
		Example: `I send a RabbitMQ command to "refunds" using "rabbitmq/refund.json"`,
		Usage:   "Publish one mandatory command to a named destination and wait for broker confirmation.",
	}, func(parent context.Context, args stepport.Arguments) error {
		d, ok := targets[args.Values[0]]
		if !ok || args.Table != nil || args.DocString != nil {
			return errors.New("expected a registered RabbitMQ command destination and a fixture only")
		}
		ctx, cancel := context.WithTimeout(parent, c.Timeout)
		defer cancel()
		if err := commandContextError(ctx); err != nil {
			return canceled(err)
		}
		sc, _ := stepport.FromContext(ctx)
		resource, err := sc.Load(args.Values[1])
		if err != nil || resource.Format != "json" && resource.Format != "yaml" {
			return errCommandFixture
		}
		msg, err := commandMessage(resource.Value, c.MaxBodyBytes)
		if err != nil {
			return err
		}
		return p.send(ctx, d, msg)
	})
	return nil
}

// A dedicated channel has exactly one delivery tag. Buffered listeners must
// be installed before dispatch. The driver processes basic.return before
// the corresponding basic.ack, even if both are ready when the caller wakes.
type publication struct {
	publish  func(context.Context, string, string, bool, bool, amqp.Publishing) error
	returns  <-chan amqp.Return
	confirms <-chan amqp.Confirmation
	closed   <-chan *amqp.Error
	close    func(time.Time) error
}

func openPublication(ctx context.Context, raw string) (*publication, error) {
	conn, err := dial(ctx, raw)
	if err != nil {
		return nil, err
	}
	attempt := &publication{close: conn.CloseDeadline}
	ch, err := conn.channel()
	if err != nil {
		return attempt, err
	}
	if err = ch.Confirm(false); err != nil {
		return attempt, err
	}
	attempt.publish = ch.PublishWithContext
	attempt.returns = ch.NotifyReturn(make(chan amqp.Return, 1))
	attempt.confirms = ch.NotifyPublish(make(chan amqp.Confirmation, 1))
	attempt.closed = ch.NotifyClose(make(chan *amqp.Error, 1))
	return attempt, nil
}

// At the deadline the timer callback may not yet have closed ctx.Done.
// Check the clock before dispatch and before accepting the confirmation.
func commandContextError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if end, ok := ctx.Deadline(); ok && !time.Now().Before(end) {
		return context.DeadlineExceeded
	}
	return nil
}

func canceled(err error) error {
	return errors.Join(errors.New("RabbitMQ command canceled before dispatch"), err)
}

var errUnknown = errors.New("RabbitMQ command outcome unknown")

func (p Publisher) send(ctx context.Context, d Destination, msg amqp.Publishing) (result error) {
	if err := commandContextError(ctx); err != nil {
		return canceled(err)
	}
	attempt, err := p.open(ctx, p.cfg.URL)
	if attempt != nil {
		// Release the channel as part of closing its connection, even on
		// partial setup or cancellation. Preserve the original outcome.
		defer func() {
			if err := attempt.close(time.Now().Add(p.cfg.CleanupTimeout)); err != nil && !errors.Is(err, amqp.ErrClosed) {
				result = errors.Join(result, errors.New("RabbitMQ publisher cleanup failed"))
			}
		}()
	}
	if err := commandContextError(ctx); err != nil {
		return canceled(err)
	}
	if err != nil {
		return errors.New("RabbitMQ publisher setup failed")
	}
	err = attempt.publish(ctx, d.Exchange, d.Key, true, false, msg)
	if err != nil {
		// PublishWithContext checks cancellation before it calls Publish.
		// Once a write starts, its failure cannot exclude broker receipt.
		if err == context.Canceled || err == context.DeadlineExceeded {
			return canceled(err)
		}
		return errUnknown
	}
	return attempt.outcome(ctx)
}

func (a *publication) outcome(ctx context.Context) error {
	var ack amqp.Confirmation
	select {
	case ack = <-a.confirms:
	case <-ctx.Done():
	}
	select {
	case _, ok := <-a.returns:
		if ok {
			return errors.New("RabbitMQ command unroutable")
		}
	default:
	}
	if err := commandContextError(ctx); ack.DeliveryTag != 1 || err != nil {
		// The driver notifies close listeners before closing confirms.
		select {
		case cause := <-a.closed:
			if cause != nil && cause.Code == amqp.AccessRefused {
				return errors.New("RabbitMQ command permission denied")
			}
		default:
		}
		return errors.Join(errUnknown, err)
	}
	if !ack.Ack {
		return errors.New("RabbitMQ command rejected")
	}
	return nil
}
