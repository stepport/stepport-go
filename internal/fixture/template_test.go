package fixture

import (
	"context"
	"encoding/json"
	"io"
	"reflect"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

func TestTemplateValues(t *testing.T) {
	suite := stepport.New()
	runner := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			suite.Register(sc)
			sc.Step("^I resolve a template$", func(ctx context.Context) error {
				s, _ := stepport.FromContext(ctx)
				input := map[string]any{
					"key":     "items",
					"literal": `a"b${unknown}`,
					"array":   []any{json.Number("9007199254740993"), nil, true},
				}
				if err := s.Set("input", input); err != nil {
					return err
				}
				v, err := Resolve(s, map[string]any{
					"${input.key}": []any{"${input.array}", "${input.literal}", "${input.array[1]}"},
					"label":        "n=${input.array[0]},ok=${input.array[2]}",
					"id":           "${uuid()}",
				})
				if err != nil {
					return err
				}
				result := v.(map[string]any)
				if !uuid.MatchString(result["id"].(string)) || result["label"] != "n=9007199254740993,ok=true" ||
					!reflect.DeepEqual(result["items"], []any{input["array"], input["literal"], nil}) {
					t.Errorf("unexpected result %v", v)
				}
				for _, bad := range []any{
					"${missing}", "prefix-${input.array}", "${unfinished",
					map[string]any{"${input.key}": 1, "items": 2},
					map[string]any{"${missing}": "x"},
					map[string]any{"bad": []any{"${missing}"}},
				} {
					if _, err := Resolve(s, bad); err == nil {
						t.Errorf("accepted %v", bad)
					}
				}
				return nil
			})
		},
		Options: &godog.Options{Strict: true, Format: "progress", Output: io.Discard,
			FeatureContents: []godog.Feature{{Name: "template.feature", Contents: []byte("Feature: Templates\nScenario: Values\nGiven I resolve a template\n")}},
		},
	}
	if runner.Run() != 0 {
		t.Fatal("template scenario failed")
	}
}
