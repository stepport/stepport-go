package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/spec"
)

type stepFamily struct {
	ID, Level, Keywords, Scope string
	Steps, Related             []string
}

type stepGuide struct {
	families []stepFamily
	steps    map[string]stepport.Step
}

// Build from the installed definitions, never a project's configuration or
// files. Iterate the task map, not the lookup table, for stable results.
func loadGuide(owners ...string) (stepGuide, error) {
	var guide stepGuide
	if err := json.Unmarshal([]byte(spec.StepFamilies()), &guide.families); err != nil {
		return stepGuide{}, err
	}
	suite := builtinSuite()
	extra, err := catalogues(owners).install(suite, optionalCatalogues())
	if err != nil {
		return stepGuide{}, err
	}
	guide.families = append(guide.families, extra...)
	steps, err := suite.Catalogue()
	if err != nil {
		return stepGuide{}, err
	}
	guide.steps = make(map[string]stepport.Step, len(steps))
	for _, step := range steps {
		if len(owners) > 0 {
			if match, err := suite.Match(step.Example); err != nil || match.ID != step.ID {
				return stepGuide{}, fmt.Errorf("ambiguous example for %s", step.ID)
			}
		}
		guide.steps[step.ID] = step
	}
	if err := guide.validateCompletions(); err != nil {
		return stepGuide{}, err
	}
	return guide, nil
}

// The registry checks step IDs and patterns. A family alias can still
// collide with another completion even when the IDs are distinct.
func (g stepGuide) validateCompletions() error {
	families := make(map[string]bool)
	prefixes := map[string]bool{"sp-health": true, "sp-payment": true}
	for _, family := range g.families {
		if families[family.ID] || len(family.Steps) == 0 {
			return fmt.Errorf("duplicate or empty step family %s", family.ID)
		}
		families[family.ID] = true
		for _, id := range family.Steps {
			if _, ok := g.steps[id]; !ok {
				return fmt.Errorf("unknown step %s in task guide", id)
			}
			for _, prefix := range []string{snippetPrefix(id), family.prefix(id)} {
				if prefixes[prefix] {
					return fmt.Errorf("duplicate completion prefix %s", prefix)
				}
				prefixes[prefix] = true
			}
		}
	}
	return nil
}

func runSteps(args []string, stdout, stderr io.Writer) int {
	args, selected, err := authoringArgs(args)
	if err != nil {
		return write(stderr, usage, 2)
	}
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		return write(stdout, usage, 0)
	}
	var family, id string
	if len(args) == 2 && (args[0] == "--family" || args[0] == "--id") {
		if args[0] == "--family" {
			family = args[1]
		} else {
			id = args[1]
		}
		args = args[1:]
	}
	for _, arg := range args {
		if strings.TrimSpace(arg) == "" || strings.HasPrefix(arg, "-") {
			return write(stderr, usage, 2)
		}
	}
	guide, err := loadGuide(selected...)
	if err != nil {
		return write(stderr, "stepport steps: cannot load catalogue\n", 1)
	}
	var terms []string
	if family == "" && id == "" && len(args) != 0 {
		if _, exact := guide.steps[args[0]]; exact && len(args) == 1 {
			id = args[0]
		} else {
			terms = strings.Fields(strings.ToLower(strings.Join(args, " ")))
		}
	}
	var out strings.Builder
	for _, group := range guide.families {
		if family != "" && group.ID != family {
			continue
		}
		started := false
		for _, key := range group.Steps {
			step := guide.steps[key]
			if id != "" && key != id || !group.matches(step, terms) {
				continue
			}
			if !started {
				if out.Len() != 0 {
					out.WriteByte('\n')
				}
				fmt.Fprintf(&out, "%s (%s)\n%s\n", group.ID, group.Level, group.Scope)
				started = true
			}
			fmt.Fprintf(&out, "  %s  %s\n", key, purpose(step))
			if id != "" {
				if err := group.explain(&out, step); err != nil {
					return write(stderr, "stepport steps: cannot render example\n", 1)
				}
			}
		}
		if started {
			fmt.Fprintf(&out, "Related families: %s\n", strings.Join(group.Related, ", "))
		}
	}
	if out.Len() == 0 {
		if len(selected) != 0 {
			return write(stderr, "stepport steps: no matching steps in the selected catalogues. Check the search and --catalogue names.\n", 1)
		}
		return write(stderr, "stepport steps: no matching built-in steps. Run stepport steps to list all.\n", 1)
	}
	if id == "" {
		flag := ""
		if len(selected) > 0 {
			flag = " --catalogue " + strings.Join(selected, ",")
		}
		fmt.Fprintf(&out, "\nUse stepport steps%s --id ID for the pattern and complete example.\n", flag)
	}
	return write(stdout, out.String(), 0)
}

func (f stepFamily) matches(step stepport.Step, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	text := strings.ToLower(strings.Join([]string{
		f.ID, f.Keywords, step.ID, step.Pattern, purpose(step), snippetPrefix(step.ID), f.prefix(step.ID),
	}, " "))
	for _, term := range terms {
		if !strings.Contains(text, term) {
			return false
		}
	}
	return true
}

func (f stepFamily) explain(out *strings.Builder, step stepport.Step) error {
	lines, err := exampleLines(step, false)
	if err != nil {
		return err
	}
	argument := "none"
	if len(lines) > 1 {
		if format, ok := strings.CutPrefix(strings.TrimSpace(lines[1]), `"""`); ok {
			argument = "Doc String (" + format + " example)"
		} else {
			argument = "Data Table with columns " + strings.TrimSpace(lines[1])
		}
	}
	fmt.Fprintf(out, "Pattern: %s\nArgument: %s\nExample after a Gherkin keyword:\n  %s\n",
		step.Pattern, argument, strings.Join(lines, "\n  "))
	fmt.Fprintf(out, "VS Code: %s or %s with --guided\n", snippetPrefix(step.ID), f.prefix(step.ID))
	var alternatives []string
	for _, id := range f.Steps {
		if id != step.ID {
			alternatives = append(alternatives, id)
		}
	}
	if len(alternatives) > 0 {
		fmt.Fprintf(out, "Also in %s: %s\n", f.ID, strings.Join(alternatives, ", "))
	}
	return nil
}

func purpose(step stepport.Step) string {
	switch step.ID {
	case "httpclient.sendInline":
		return step.Usage + " Negative example: zero amount tests rejection."
	case "httpmock.enableInline":
		return step.Usage + " Negative example: the mock returns malformed JSON."
	default:
		return step.Usage
	}
}
