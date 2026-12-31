package redact

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestCapturedSecretsAreScenarioLocal(t *testing.T) {
	first := []string{"configured"}
	second := slices.Clone(first)
	ctx := WithSecrets(t.Context(), &first)
	other := WithSecrets(ctx, &second)
	Remember(ctx, map[string]any{"private-id": []any{"one/two", json.Number("9007199254740993"), false, nil}})
	Remember(ctx, "one/two")
	Remember(ctx, "")
	Remember(other, "three")
	if !slices.Equal(first, []string{"configured", "private-id", "one/two", "9007199254740993", "false"}) ||
		!slices.Equal(second, []string{"configured", "three"}) {
		t.Fatal("secrets were lost, duplicated or shared across scenarios")
	}
	got := New(first).Text("configured private-id one/two one%2Ftwo 9007199254740993 false three")
	if got != strings.Repeat("[REDACTED] ", 6)+"three" {
		t.Fatal("expected literal and encoded captured values to be protected")
	}
}
