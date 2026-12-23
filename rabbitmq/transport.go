package rabbitmq

import (
	"context"
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

func validURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User == nil || u.User.Username() == "" ||
		strings.ContainsAny(raw, "?#") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	p, _ := u.User.Password()
	uri, err := amqp.ParseURI(raw)
	if err != nil || p == "" || uri.Port < 1 || uri.Port > 65535 ||
		len(uri.Vhost) > 255 || strings.ContainsAny(uri.Vhost+uri.Username+p, "\x00\r\n") {
		return false
	}
	return true
}

func validateConfig(c Config) error {
	if !validURL(c.URL) {
		return errors.New("invalid RabbitMQ observer URL")
	}
	if c.SetupTimeout <= 0 || c.SetupTimeout > time.Minute ||
		c.CleanupTimeout <= 0 || c.CleanupTimeout > time.Minute ||
		c.MaxDeliveries < 1 || c.MaxDeliveries > 4096 ||
		c.MaxBodyBytes < 1 || c.MaxBodyBytes > 16<<20 ||
		c.MaxTotalBytes < c.MaxBodyBytes || c.MaxTotalBytes > 64<<20 {
		return errors.New("invalid RabbitMQ observer budgets")
	}
	return nil
}

var segment = regexp.MustCompile("^[A-Za-z0-9_-]+$")

func validRoute(s string, exact bool) bool {
	if s == "" || len(s) > 255 {
		return false
	}
	for part := range strings.SplitSeq(s, ".") {
		if !exact && (part == "*" || part == "#") {
			continue
		}
		if !segment.MatchString(part) {
			return false
		}
	}
	return true
}

// Partition exchange names so a test observer cannot make a missing
// command queue appear routable to a mandatory publisher.
func commandExchange(exchange string) bool {
	for part := range strings.SplitSeq(exchange, ".") {
		if strings.EqualFold(part, "commands") {
			return true
		}
	}
	return false
}

func validateBinding(b Binding) error {
	if commandExchange(b.Exchange) || !validRoute(b.Exchange, true) || !validRoute(b.Key, false) || len(b.AdditionalKeys) > 15 {
		return errors.New("invalid RabbitMQ event binding")
	}
	// AMQP reports the routing key, not which binding matched. With a
	// wildcard primary key the broker must define the entire scope.
	if len(b.AdditionalKeys) > 0 && strings.ContainsAny(b.Key, "*#") {
		return errors.New("additional RabbitMQ bindings require an exact primary key")
	}
	seen := map[string]bool{b.Key: true}
	for _, key := range b.AdditionalKeys {
		if seen[key] || !validRoute(key, false) {
			return errors.New("invalid or duplicate RabbitMQ binding key")
		}
		seen[key] = true
	}
	return nil
}

type brokerConnection struct {
	channel     func() (*amqp.Channel, error)
	closeDriver func(time.Time) error
	abort       func()
	detach      func() bool
}

// The driver's heartbeat reader can refresh a socket read deadline while
// waiting for connection.close-ok. Keep a separate hard stop on the original
// socket, even when the caller's context has already been detached.
func (c *brokerConnection) CloseDeadline(deadline time.Time) error {
	c.detach()
	timer := time.AfterFunc(time.Until(deadline), c.abort)
	err := c.closeDriver(deadline)
	if !timer.Stop() || !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	return err
}

func dial(ctx context.Context, raw string) (*brokerConnection, error) {
	// Keep cancellation active through TLS, AMQP setup and all synchronous
	// channel RPCs. The driver clears socket deadlines after the handshake.
	c := new(brokerConnection)
	conn, err := amqp.DialConfig(raw, amqp.Config{
		Heartbeat: 5 * time.Second,
		Dial: func(network, addr string) (net.Conn, error) {
			socket, err := new(net.Dialer).DialContext(ctx, network, addr)
			if err == nil {
				c.abort = func() { _ = socket.Close() }
				c.detach = context.AfterFunc(ctx, c.abort)
			}
			return socket, err
		},
	})
	if err != nil {
		if c.detach != nil {
			c.detach()
		}
		return nil, err
	}
	c.channel = conn.Channel
	c.closeDriver = conn.CloseDeadline
	return c, nil
}

func start(parent context.Context, c Config, b Binding) (*observation, error) {
	if err := parent.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(parent, c.SetupTimeout)
	defer cancel()
	conn, err := dial(ctx, c.URL)
	if err != nil {
		return nil, errors.Join(ctx.Err(), errors.New("RabbitMQ observer connection failed"))
	}

	// Connection ownership also covers partial setup. Closing it releases
	// the dedicated channel, consumer and any server-named exclusive queue.
	o := newObservation(c)
	o.connection = conn
	events, err := subscribe(conn, b)
	conn.detach()
	if err = errors.Join(ctx.Err(), err); err != nil {
		return nil, errors.Join(err, o.close(context.WithoutCancel(parent)))
	}
	o.stop, o.done = make(chan struct{}), make(chan struct{})
	o.ready = time.Now()
	go o.collect(events)
	return o, nil
}

type subscription struct {
	deliveries <-chan amqp.Delivery
	cancelled  <-chan string
	closed     <-chan *amqp.Error
}

func subscribe(conn *brokerConnection, b Binding) (subscription, error) {
	var s subscription
	ch, err := conn.channel()
	if err != nil {
		return s, errors.New("RabbitMQ observer channel setup failed")
	}
	s.closed = ch.NotifyClose(make(chan *amqp.Error, 1))
	s.cancelled = ch.NotifyCancel(make(chan string, 1))
	// One unacknowledged delivery at a time bounds the client's queue. An
	// overflow is terminal, so another delivery cannot bypass the budget.
	if err = ch.Qos(1, 0, false); err != nil {
		return s, errors.New("RabbitMQ observer prefetch setup failed")
	}
	q, err := ch.QueueDeclare("", false, true, true, false, nil)
	if err != nil || q.Name == "" {
		return s, errors.New("RabbitMQ observer queue setup failed")
	}
	for _, key := range append([]string{b.Key}, b.AdditionalKeys...) {
		if err = ch.QueueBind(q.Name, key, b.Exchange, false, nil); err != nil {
			return s, errors.New("RabbitMQ observer binding failed")
		}
	}
	// Waiting for consume-ok is the final readiness barrier.
	s.deliveries, err = ch.Consume(q.Name, "", false, true, false, false, nil)
	if err != nil {
		return s, errors.New("RabbitMQ observer consumer setup failed")
	}
	return s, nil
}

func (o *observation) collect(s subscription) {
	defer close(o.done)
	for {
		select {
		case <-o.stop:
			return
		case _, failed := <-s.closed:
			if failed {
				o.fail(errors.New("RabbitMQ observer channel lost"))
			} else {
				o.fail(errors.New("RabbitMQ observer channel closed"))
			}
			return
		case <-s.cancelled:
			o.fail(errors.New("RabbitMQ observer consumer lost"))
			return
		case msg, ok := <-s.deliveries:
			if !ok {
				o.fail(errors.New("RabbitMQ observer delivery stream lost"))
				return
			}
			if err := o.add(delivery{
				exchange: msg.Exchange, routingKey: msg.RoutingKey,
				messageID: msg.MessageId, correlationID: msg.CorrelationId,
				contentType: msg.ContentType, typ: msg.Type, headers: msg.Headers, body: msg.Body,
			}); err != nil {
				return
			}
			if err := msg.Ack(false); err != nil {
				o.fail(errors.New("RabbitMQ observer acknowledgement failed"))
				return
			}
		}
	}
}

func (o *observation) close(ctx context.Context) error {
	o.closeOnce.Do(func() {
		o.fail(errors.New("RabbitMQ observer closed"))
		ctx, cancel := context.WithTimeout(ctx, o.cleanupTimeout)
		defer cancel()
		deadline, _ := ctx.Deadline()
		if o.stop != nil {
			close(o.stop)
		}
		if o.connection != nil {
			if err := o.connection.CloseDeadline(deadline); err != nil && !errors.Is(err, amqp.ErrClosed) {
				o.closeErr = errors.New("RabbitMQ observer connection cleanup failed")
			}
		}
		if o.done != nil {
			select {
			case <-o.done:
			case <-ctx.Done():
				o.closeErr = errors.Join(o.closeErr, errors.New("RabbitMQ observer worker cleanup timed out"))
			}
		}
	})
	return o.closeErr
}
