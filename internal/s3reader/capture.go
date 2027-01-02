package s3reader

import (
	"context"
	"errors"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/s3match"
)

// VerifiedField selects from the frozen response only. Re-resolve the key
// locally so changing a binding variable cannot transfer an earlier match.
func VerifiedField(ctx context.Context, name, path string) (any, error) {
	missing := errors.New("no verified S3 object")
	s, ok := ctx.Value(scopeKey{}).(*scope)
	sc, active := stepport.FromContext(ctx)
	if !ok || !active || s.owner != sc {
		return nil, missing
	}
	result, found := s.verified[name]
	if !found {
		return nil, missing
	}
	key, err := s.definitions[name].key(sc, s.config.Prefix)
	if err != nil || key != result.key {
		delete(s.verified, name)
		return nil, missing
	}
	source, field, err := s3match.CapturePath(path)
	if err != nil {
		return nil, err
	}
	invalid := errors.New("expected exactly one non-null verified S3 field")
	if source == "metadata" {
		value, selected := result.metadata[field]
		if !selected {
			return nil, invalid
		}
		return value, nil
	}
	if !result.json {
		return nil, invalid
	}
	body, err := fixture.Decode([]byte(result.body))
	if err != nil {
		return nil, invalid
	}
	values, err := stepport.JSONPath(map[string]any{"body": body}, path)
	if err != nil || len(values) != 1 || values[0] == nil {
		return nil, invalid
	}
	return values[0], nil
}
