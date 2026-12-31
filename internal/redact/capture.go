package redact

import (
	"context"
	"encoding/json"
	"strconv"
)

type secretsKey struct{}

// WithSecrets shares the scenario's existing diagnostic protection with
// extensions. The list is private to one sequential scenario.
func WithSecrets(ctx context.Context, secrets *[]string) context.Context {
	return context.WithValue(ctx, secretsKey{}, secrets)
}

// Remember protects captured values in later diagnostics, even after a
// variable is replaced. A subsequent step may use just one nested field.
func Remember(ctx context.Context, value any) {
	secrets, _ := ctx.Value(secretsKey{}).(*[]string)
	if secrets == nil {
		return
	}
	seen := make(map[string]bool, len(*secrets))
	for _, s := range *secrets {
		seen[s] = true
	}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			*secrets = append(*secrets, s)
		}
	}
	var visit func(any)
	visit = func(v any) {
		switch x := v.(type) {
		case string:
			add(x)
		case json.Number:
			add(x.String())
		case bool:
			add(strconv.FormatBool(x))
		case []any:
			for _, item := range x {
				visit(item)
			}
		case map[string]any:
			for name, item := range x {
				// A dynamic member name can itself be a private identifier.
				add(name)
				visit(item)
			}
		}
	}
	visit(value)
}
