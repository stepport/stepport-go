package httpclient

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"path"
	"strings"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/fixture"
)

// JSON remains the default for endpoints that omit or mislabel Content-Type.
// YAML is more permissive, so only use it for explicitly labelled responses.
func structuredResponse(ctx context.Context) (any, error) {
	body, err := responseBody(ctx)
	if err != nil {
		return nil, err
	}
	contentType := ctx.Value(stateKey{}).(*state).last.header.Get("Content-Type")
	media, _, _ := mime.ParseMediaType(contentType)
	decode, format := fixture.Decode, "JSON"
	if media == "application/yaml" || media == "text/yaml" || media == "application/x-yaml" ||
		media == "text/x-yaml" || strings.HasSuffix(media, "+yaml") {
		decode, format = fixture.DecodeYAML, "YAML"
	}
	value, err := decode(body)
	if err != nil {
		return nil, fmt.Errorf("invalid HTTP response %s: %w", format, err)
	}
	return value, nil
}

func match(ctx context.Context, args stepport.Arguments) error {
	name := args.Values[0]
	sc, _ := stepport.FromContext(ctx)
	switch strings.ToLower(path.Ext(name)) {
	case ".json", ".yaml", ".yml":
		actual, err := structuredResponse(ctx)
		if err != nil {
			return err
		}
		return sc.MatchFixture(name, actual)
	case ".xml", ".txt", ".text":
		body, err := responseBody(ctx)
		if err != nil {
			return err
		}
		return sc.MatchFixture(name, string(body))
	default:
		return errors.New("expected a JSON, YAML, XML or text response fixture")
	}
}
