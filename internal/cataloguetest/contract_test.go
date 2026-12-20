package cataloguetest

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/cucumber/godog"
)

func TestPortableForms(t *testing.T) {
	data, err := os.ReadFile("testdata/multiple.json")
	if err != nil {
		t.Fatal(err)
	}
	read := func(t *testing.T) Contract {
		t.Helper()
		var c Contract
		if err := json.Unmarshal(data, &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	for name, edit := range map[string]func(*Contract){
		"duplicate ID":       func(c *Contract) { c.AdditionalSteps[0].ID = c.Step.ID },
		"duplicate pattern":  func(c *Contract) { c.AdditionalSteps[0].Pattern = c.Step.Pattern },
		"missing case":       func(c *Contract) { c.StepCases = c.StepCases[:2] },
		"wrong owner":        func(c *Contract) { c.Step.ID = "other.one" },
		"unsupported slot":   func(c *Contract) { c.Step.Pattern = "sample {word}" },
		"unknown shape":      func(c *Contract) { c.Step.Argument = "body" },
		"short row":          func(c *Contract) { c.AdditionalSteps[0].ExampleTable[1] = []string{"one"} },
		"missing media type": func(c *Contract) { delete(c.AdditionalSteps[1].ExampleDoc, "mediaType") },
	} {
		t.Run(name, func(t *testing.T) {
			c := read(t)
			edit(&c)
			if c.Validate("sample") == nil {
				t.Fatal("invalid form accepted")
			}
		})
	}

	c := read(t)
	if err := c.Validate("sample"); err != nil {
		t.Fatal(err)
	}
	features, err := godog.TestSuite{Options: &godog.Options{Paths: []string{"testdata/multiple.feature"}}}.RetrieveFeatures()
	if err != nil {
		t.Fatal(err)
	}
	steps := features[0].Pickles[0].Steps
	forms := c.Forms()
	if len(forms) != 3 || len(steps) != len(forms) {
		t.Fatal("expected the primary step and two additional examples")
	}
	for i, f := range forms {
		if exact, err := f.ExampleMatch(steps[i]); err != nil || !exact {
			t.Fatalf("%s: expected a complete example, got %v", f.ID, err)
		}
	}

	// A second legitimate use of a table may supply more data. It cannot
	// substitute for the published example, and it still needs the right header.
	table := steps[1].Argument.DataTable
	table.Rows = append(table.Rows, table.Rows[1])
	if exact, err := forms[1].ExampleMatch(steps[1]); err != nil || exact {
		t.Fatal("an extra row should be valid but distinct from the example")
	}
	table.Rows[0].Cells[0].Value = "other"
	if _, err := forms[1].ExampleMatch(steps[1]); err == nil {
		t.Fatal("invalid header accepted")
	}
}
