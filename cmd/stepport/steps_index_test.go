package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stepport/stepport-go"
)

var updateStepIndex = flag.Bool("update-step-index", false, "refresh the generated tables in the two step guides")

type stepFamily struct {
	ID, Level      string
	Steps, Related []string
}

// The task map adds navigation only. Text, arguments and links come from the
// same registered examples and passing scenarios as the editor completions.
func checkTaskIndex(t *testing.T, root string, catalogue []stepport.Step, examples map[string]paymentStep) {
	data, err := os.ReadFile(filepath.Join(root, "spec", "step-families.json"))
	if err != nil {
		t.Fatal(err)
	}
	var families []stepFamily
	if err := json.Unmarshal(data, &families); err != nil {
		t.Fatal(err)
	}
	en, pt := make(map[string]string), portuguesePurposes()
	for _, form := range catalogue {
		en[form.ID] = form.Usage
	}
	if len(pt) != len(en) {
		t.Fatal("expected one Portuguese purpose per built-in step")
	}
	if err := validateFamilies(families, en, pt); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"en", "pt-BR"} {
		path := filepath.Join(root, "docs", lang, "steps.md")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		doc := strings.ReplaceAll(string(data), "\r\n", "\n")
		usage := en
		if lang == "pt-BR" {
			usage = pt
		}
		want, err := renderIndex(doc, lang, families, usage, examples)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if want == doc {
			continue
		}
		if !*updateStepIndex {
			t.Errorf("%s is stale. Run go test ./cmd/stepport -run TestSnippetPaymentExamples -args -update-step-index", path)
		} else if err := os.WriteFile(path, []byte(want), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func validateFamilies(families []stepFamily, en, pt map[string]string) error {
	ids := make(map[string]bool)
	owners := make(map[string]string)
	for _, f := range families {
		switch f.Level {
		case "essential", "component", "reliability", "specialized":
		default:
			return fmt.Errorf("unknown learning level %q", f.Level)
		}
		if f.ID == "" || ids[f.ID] || len(f.Steps) == 0 || len(f.Related) == 0 {
			return fmt.Errorf("empty or duplicate family, missing steps or links in %q", f.ID)
		}
		ids[f.ID] = true
		for _, id := range f.Steps {
			if en[id] == "" || strings.TrimSpace(pt[id]) == "" {
				return fmt.Errorf("unknown step or missing purpose for %q", id)
			}
			if prev := owners[id]; prev != "" {
				return fmt.Errorf("%s belongs to both %s and %s", id, prev, f.ID)
			}
			owners[id] = f.ID
		}
	}
	for id := range en {
		if owners[id] == "" {
			return fmt.Errorf("no family for %s", id)
		}
	}
	for _, f := range families {
		for _, related := range f.Related {
			if !ids[related] || related == f.ID {
				return fmt.Errorf("%s has invalid related family %q", f.ID, related)
			}
		}
	}
	return nil
}

func TestInvalidStepFamilies(t *testing.T) {
	usage := map[string]string{"a": "Send", "b": "Check", "c": "Upload"}
	for _, tc := range []struct {
		name    string
		steps   []string
		related string
		want    string
	}{
		{"missing", []string{"a"}, "check", "no family for c"},
		{"duplicate", []string{"a", "b", "c"}, "check", "belongs to both"},
		{"unknown", []string{"typo"}, "check", "unknown step"},
		{"link", []string{"a", "c"}, "old", "invalid related family"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			families := []stepFamily{
				{"send", "essential", tc.steps, []string{tc.related}},
				{"check", "essential", []string{"b"}, []string{"send"}},
			}
			if err := validateFamilies(families, usage, usage); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// Only replace marked tables. The heading text and explanations belong to the
// authors of each guide. Check the family order and learning level in both.
func renderIndex(doc, lang string, families []stepFamily, usage map[string]string, examples map[string]paymentStep) (string, error) {
	heading := regexp.MustCompile(`(?m)^<a id="([a-z0-9-]+)"></a>\n(###?) (.+)$`)
	titles := make(map[string]string)
	level, i := "", 0
	for _, match := range heading.FindAllStringSubmatch(doc, -1) {
		id := match[1]
		if match[2] == "##" {
			level = id
			continue
		}
		if i >= len(families) || families[i].ID != id || families[i].Level != level {
			return "", fmt.Errorf("unexpected family %q or level %q", id, level)
		}
		titles[id] = match[3]
		i++
	}
	if i != len(families) {
		return "", fmt.Errorf("missing heading for family %s", families[i].ID)
	}
	header, more, table := "Purpose and ID | Example and scenario", "Related", "Table"
	if lang == "pt-BR" {
		header, more, table = "Objetivo e ID | Exemplo e cenário", "Veja também", "Tabela"
	}
	const start, end = "<!-- steps -->\n", "<!-- /steps -->"
	var out strings.Builder
	for _, f := range families {
		before, rest, ok := strings.Cut(doc, start)
		if !ok || !strings.Contains(before, `<a id="`+f.ID+`"></a>`) {
			return "", fmt.Errorf("missing table for %s", f.ID)
		}
		block, after, ok := strings.Cut(rest, end)
		if !ok || strings.Contains(block, "<a id=") || strings.Contains(block, start) {
			return "", fmt.Errorf("unterminated table for %s", f.ID)
		}
		fmt.Fprintf(&out, "%s%s\n| %s |\n|---|---|\n", before, start, header)
		var details strings.Builder
		for _, id := range f.Steps {
			ex := examples[id]
			arg := ""
			if ex.Argument != nil {
				if ex.Argument.DataTable != nil {
					arg = " · " + table
				} else {
					arg = " · Doc String (" + ex.Argument.DocString.MediaType + ")"
				}
				fmt.Fprintf(&details, "\n<details>\n<summary>%s%s</summary>\n\n```gherkin\n%s\n```\n\n</details>\n",
					id, arg, ex.snippet)
			}
			fmt.Fprintf(&out, "| %s<br>`%s` | `%s`<br>[%s%s](../../acceptance/features/%s) |\n",
				usage[id], id, strings.ReplaceAll(ex.Text, "|", "\\|"), ex.scenario, arg, ex.file)
		}
		out.WriteString(details.String())
		var links []string
		for _, rel := range f.Related {
			links = append(links, fmt.Sprintf("[%s](#%s)", titles[rel], rel))
		}
		fmt.Fprintf(&out, "\n%s · %s\n\n%s", more, strings.Join(links, " · "), end)
		doc = after
	}
	if strings.Contains(doc, start) {
		return "", fmt.Errorf("unexpected extra table")
	}
	out.WriteString(doc)
	return out.String(), nil
}
