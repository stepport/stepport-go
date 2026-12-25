package rabbitmq

import (
	"encoding/json"
	"errors"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stepport/stepport-go/internal/commandfixture"
)

var errCommandFixture = errors.New("invalid RabbitMQ command fixture")

// The fixture supplies data only. Neither the envelope nor a template
// can change the registered route or override AMQP publish flags.
func commandMessage(value any, maxBody int) (amqp.Publishing, error) {
	var msg amqp.Publishing
	root, _ := value.(map[string]any)
	props, _ := root["properties"].(map[string]any)
	headers, _ := root["headers"].(map[string]any)
	body, _ := root["body"].(map[string]any)
	if len(root) != 3 || len(props) != 4 || headers == nil || len(headers) > commandfixture.MaxHeaders || body == nil {
		return msg, errCommandFixture
	}
	msg.ContentType, _ = props["contentType"].(string)
	msg.MessageId, _ = props["messageId"].(string)
	msg.CorrelationId, _ = props["correlationId"].(string)
	msg.Type, _ = props["type"].(string)
	if msg.ContentType != "application/json" || !commandfixture.ShortString(msg.MessageId) ||
		!commandfixture.ShortString(msg.CorrelationId) || !commandfixture.ShortString(msg.Type) {
		return msg, errCommandFixture
	}
	table := make(amqp.Table, len(headers))
	for name, field := range headers {
		v, ok := commandHeader(field)
		if !ok || !commandfixture.HeaderName(name) {
			return msg, errCommandFixture
		}
		table[name] = v
	}
	// Bound the encoded table separately from the body, leaving room
	// for all properties even with the minimum AMQP frame size.
	left := commandfixture.MaxHeaderBytes
	if _, err := copyTable(table, &left, 0); err != nil {
		return msg, errCommandFixture
	}
	data, err := json.Marshal(body)
	if err != nil || len(data) > maxBody {
		return msg, errCommandFixture
	}
	msg.Headers, msg.Body = table, data
	return msg, nil
}

func commandHeader(value any) (any, bool) {
	item, _ := value.(map[string]any)
	v, present := item["value"]
	if len(item) != 2 || !present {
		return nil, false
	}
	return commandfixture.Header(item["type"], v)
}
