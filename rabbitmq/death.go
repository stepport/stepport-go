package rabbitmq

import (
	"encoding/json"
	"errors"
	"strconv"
	"unicode/utf8"
)

var errDeath = errors.New("malformed RabbitMQ x-death metadata")

// RabbitMQ compresses history by {queue, reason}, newest entry first.
// Index those pairs so a receipt never relies on position or borrows a
// count or route from another entry. copyTable has already charged and
// detached every field, including timestamps outside this projection.
func deathHistory(value any) (map[string]any, error) {
	entries, ok := value.([]any)
	if !ok || len(entries) == 0 || len(entries) > 256 {
		return nil, errDeath
	}
	queues := make(map[string]any)
	for _, raw := range entries {
		table, ok := raw.(map[string]any)
		if !ok {
			return nil, errDeath
		}
		queue, q := table["queue"].(string)
		reason, r := table["reason"].(string)
		exchange, e := table["exchange"].(string)
		count, c := table["count"].(int64)
		keys, k := table["routing-keys"].([]any)
		if !q || queue == "" || !utf8.ValidString(queue) ||
			!r || reason == "" || !utf8.ValidString(reason) ||
			!e || !utf8.ValidString(exchange) || !c || count <= 0 || !k || len(keys) == 0 {
			return nil, errDeath
		}
		for _, key := range keys {
			if s, ok := key.(string); !ok || !utf8.ValidString(s) {
				return nil, errDeath
			}
		}
		reasons, ok := queues[queue].(map[string]any)
		if !ok {
			reasons = make(map[string]any)
			queues[queue] = reasons
		}
		if _, exists := reasons[reason]; exists {
			return nil, errDeath
		}
		reasons[reason] = map[string]any{
			"count": json.Number(strconv.FormatInt(count, 10)), "exchange": exchange, "routing-keys": keys,
		}
	}
	return map[string]any{"type": "array", "value": queues}, nil
}
