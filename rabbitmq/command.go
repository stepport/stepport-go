package rabbitmq

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	amqp "github.com/rabbitmq/amqp091-go"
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
	if len(root) != 3 || len(props) != 4 || headers == nil || len(headers) > 16 || body == nil {
		return msg, errCommandFixture
	}
	msg.ContentType, _ = props["contentType"].(string)
	msg.MessageId, _ = props["messageId"].(string)
	msg.CorrelationId, _ = props["correlationId"].(string)
	msg.Type, _ = props["type"].(string)
	if msg.ContentType != "application/json" || !shortString(msg.MessageId) ||
		!shortString(msg.CorrelationId) || !shortString(msg.Type) {
		return msg, errCommandFixture
	}
	table := make(amqp.Table, len(headers))
	for name, field := range headers {
		v, ok := commandHeader(field)
		if !ok || !headerName.MatchString(name) || strings.HasPrefix(strings.ToLower(name), "x-") {
			return msg, errCommandFixture
		}
		table[name] = v
	}
	// Bound the encoded table separately from the body, leaving room
	// for all properties even with the minimum AMQP frame size.
	left := 2 << 10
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

func shortString(v string) bool {
	return strings.TrimSpace(v) != "" && len(v) <= 255 && utf8.ValidString(v) && !strings.ContainsAny(v, "\x00\r\n")
}

var headerName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,62}$`)

func commandHeader(value any) (any, bool) {
	item, _ := value.(map[string]any)
	v, present := item["value"]
	if len(item) != 2 || !present {
		return nil, false
	}
	switch item["type"] {
	case "bool":
		b, ok := v.(bool)
		return b, ok
	case "void":
		return nil, v == nil
	case "longstr":
		s, ok := v.(string)
		return s, ok && utf8.ValidString(s)
	}
	// Template values can supply native integers as well as json.Number.
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	switch item["type"] {
	case "int8":
		i, err := strconv.ParseInt(string(raw), 10, 8)
		return int8(i), err == nil
	case "int16":
		i, err := strconv.ParseInt(string(raw), 10, 16)
		return int16(i), err == nil
	case "int32":
		i, err := strconv.ParseInt(string(raw), 10, 32)
		return int32(i), err == nil
	case "int64":
		i, err := strconv.ParseInt(string(raw), 10, 64)
		return i, err == nil
	}
	return nil, false
}
