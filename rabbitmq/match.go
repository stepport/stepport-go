package rabbitmq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/fixture"
)

type predicate func(any) (bool, error)

func receive(ctx context.Context, o *observation, b Binding, name string, duration time.Duration) error {
	bounded, cancel := context.WithTimeout(ctx, duration)
	defer cancel()
	if err := bounded.Err(); err != nil {
		return err
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".json", ".yaml", ".yml":
	default:
		return errors.New("expected a JSON or YAML RabbitMQ event fixture")
	}
	sc, _ := stepport.FromContext(ctx)
	match, err := sc.PrepareFixture(name)
	if err != nil {
		return errors.New("invalid RabbitMQ event fixture or unresolved binding")
	}
	return await(bounded, o, b, match)
}

// Run the predicate on the scenario goroutine, once per candidate. A change
// notification and its snapshot are acquired together, even for early events.
func await(ctx context.Context, o *observation, b Binding, match predicate) error {
	var selected selection
	seen := 0
	reason := "no deliveries"
	deadline, _ := ctx.Deadline()
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("RabbitMQ observer %s: %s: %w", b.Name, reason, err)
		}
		deliveries, changed, err := o.snapshot()
		if err != nil {
			return err
		}
		for ; seen < len(deliveries); seen++ {
			if ctx.Err() != nil || !time.Now().Before(deadline) {
				break
			}
			d := deliveries[seen]
			if d.exchange != b.Exchange || !primaryRoute(b.Key, d.routingKey) {
				if reason == "no deliveries" {
					reason = "only unrelated deliveries or unexpected routes"
				}
				continue
			}
			candidate, err := envelope(d)
			if err != nil {
				return err
			}
			ok, err := match(candidate)
			if err != nil {
				return errors.New("RabbitMQ event comparison failed")
			}
			if !ok {
				reason = "no matching event on the observed route"
				continue
			}
			selected.include(&deliveries[seen])
			if selected.ambiguous {
				break
			}
		}
		if selected.only != nil || selected.ambiguous {
			if done, err := o.freeze(ctx, selected, changed); done || err != nil {
				return err
			}
			continue
		}
		select {
		case <-changed:
		case <-ctx.Done():
		}
	}
}

// An exact primary key defines the relevant route. With a topic subscription
// the fixture specifies the route and every delivered key is in scope.
func primaryRoute(key, actual string) bool {
	return key == actual || strings.ContainsAny(key, "*#")
}

// Normalize all sections from one delivery. Do not parse payloads as templates
// or let typed header names overwrite AMQP properties.
func envelope(d delivery) (map[string]any, error) {
	body, err := fixture.Decode(d.body)
	if err != nil {
		return nil, errors.New("malformed JSON in a related RabbitMQ delivery")
	}
	headers := make(map[string]any, len(d.headers))
	for name, v := range d.headers {
		if name == "x-death" {
			history, err := deathHistory(v)
			if err != nil {
				return nil, err
			}
			headers[name] = history
			continue
		}
		kind, value, ok := header(v)
		if !ok || !utf8.ValidString(name) {
			return nil, errors.New("unsupported RabbitMQ application header")
		}
		headers[name] = map[string]any{"type": kind, "value": value}
	}
	return map[string]any{
		"exchange": d.exchange, "routingKey": d.routingKey,
		"properties": map[string]any{
			"messageId": d.messageID, "correlationId": d.correlationID, "contentType": d.contentType, "type": d.typ,
		},
		"headers": headers, "body": body,
	}, nil
}

func header(value any) (string, any, bool) {
	switch v := value.(type) {
	case string:
		return "longstr", v, utf8.ValidString(v)
	case bool:
		return "bool", v, true
	case nil:
		return "void", nil, true
	case int8, uint8, int16, uint16, int32, uint32, int64:
		return fmt.Sprintf("%T", v), json.Number(fmt.Sprint(v)), true
	default:
		return "", nil, false
	}
}
