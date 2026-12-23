package rabbitmq

import (
	"bytes"
	"errors"
	"slices"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// The driver and the scenario never share mutable delivery data. Only retain
// the fields used for matching, with a local monotonic arrival time.
type delivery struct {
	at                       time.Time
	exchange, routingKey     string
	messageID, correlationID string
	contentType, typ         string
	headers                  map[string]any
	body                     []byte
}

type observation struct {
	ready                             time.Time
	maxDeliveries, maxBody, remaining int
	mu                                sync.Mutex
	history                           []delivery
	selected                          selection
	changed                           chan struct{}
	terminal                          error

	cleanupTimeout time.Duration
	connection     *brokerConnection
	stop, done     chan struct{}
	closeOnce      sync.Once
	closeErr       error
}

func newObservation(c Config) *observation {
	return &observation{
		ready: time.Now(), changed: make(chan struct{}),
		maxDeliveries: c.MaxDeliveries, maxBody: c.MaxBodyBytes, remaining: c.MaxTotalBytes,
		cleanupTimeout: c.CleanupTimeout,
	}
}

// The returned view is read-only and remains stable after another delivery.
// Subscribe under the same lock as the read so a waiter cannot miss a change.
func (o *observation) snapshot() ([]delivery, <-chan struct{}, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clip(o.history), o.changed, o.terminal
}

func (o *observation) fail(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	_ = o.failLocked(err)
}

func (o *observation) failLocked(err error) error {
	if o.terminal == nil {
		o.terminal = err
		o.history = nil
		o.selected = selection{}
		close(o.changed)
	}
	return o.terminal
}

func (o *observation) add(d delivery) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.terminal != nil {
		return o.terminal
	}
	// Assign arrival under the snapshot lock. A delayed append cannot
	// introduce a pre-boundary delivery after a window's final read.
	d.at = time.Now()
	if len(o.history) >= o.maxDeliveries {
		return o.failLocked(errors.New("RabbitMQ observer delivery limit exceeded"))
	}
	if len(d.body) > o.maxBody {
		return o.failLocked(errors.New("RabbitMQ observer body byte limit exceeded"))
	}

	// Charge the body, six AMQP short strings and a field table. Enforce the
	// same budget on every event before decoding, regardless of correlation.
	o.remaining -= len(d.body) + 6 + len(d.exchange) + len(d.routingKey) +
		len(d.messageID) + len(d.correlationID) + len(d.contentType) + len(d.typ)
	var err error
	d.headers, err = copyTable(d.headers, &o.remaining, 0)
	if err != nil {
		return o.failLocked(err)
	}
	d.body = bytes.Clone(d.body)
	o.history = append(o.history, d)
	close(o.changed)
	o.changed = make(chan struct{})
	return nil
}

var errTotal = errors.New("RabbitMQ observer total byte limit exceeded")

// Keep the AMQP scalar types and detach mutable values, including nested
// headers. Count length prefixes, key bytes, type tags and encoded values.
func copyTable(src map[string]any, left *int, depth int) (map[string]any, error) {
	*left -= 4
	if *left < 0 {
		return nil, errTotal
	}
	out := make(map[string]any)
	for k, v := range src {
		*left -= 1 + len(k)
		value, err := copyField(v, left, depth+1)
		if err != nil {
			return nil, err
		}
		out[k] = value
	}
	return out, nil
}

func copyField(v any, left *int, depth int) (any, error) {
	if depth > 16 {
		return nil, errors.New("RabbitMQ observer header nesting limit exceeded")
	}
	*left-- // field type
	switch x := v.(type) {
	case nil:
	case bool, int8, uint8:
		*left--
	case int16, uint16:
		*left -= 2
	case int32, uint32, float32:
		*left -= 4
	case amqp.Decimal:
		*left -= 5
	case int64, float64, time.Time:
		*left -= 8
	case string:
		*left -= 4 + len(x)
	case []byte:
		*left -= 4 + len(x)
		if *left >= 0 {
			return bytes.Clone(x), nil
		}
	case amqp.Table:
		return copyTable(x, left, depth)
	case map[string]any:
		return copyTable(x, left, depth)
	case []any:
		*left -= 4
		if len(x) > *left {
			return nil, errTotal
		}
		out := make([]any, len(x))
		for i, item := range x {
			value, err := copyField(item, left, depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = value
		}
		return out, nil
	default:
		return nil, errors.New("RabbitMQ observer unsupported header type")
	}
	if *left < 0 {
		return nil, errTotal
	}
	return v, nil
}
