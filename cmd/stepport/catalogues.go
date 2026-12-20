package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/cataloguetest"
	"github.com/stepport/stepport-go/spec"
)

// A zero selection preserves the installed HTTP-only commands. Always add
// the same catalogues in the same order, even for repeated flags.
type catalogues []string

func (c *catalogues) add(raw string) error {
	for owner := range strings.SplitSeq(raw, ",") {
		if spec.StorageCatalogue(owner) == "" || slices.Contains(*c, owner) {
			return errors.New("expected distinct optional catalogues")
		}
		*c = append(*c, owner)
	}
	slices.Sort(*c)
	return nil
}

// Keep the existing positional search, --family, --id and --guided syntax.
func authoringArgs(args []string) ([]string, catalogues, error) {
	var selected catalogues
	var rest []string
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		name, value, assigned := strings.Cut(arg, "=")
		if name != "--catalogue" {
			rest = append(rest, arg)
			continue
		}
		if !assigned && len(args) > 0 {
			value, args = args[0], args[1:]
		}
		if err := selected.add(value); err != nil {
			return nil, nil, err
		}
	}
	return rest, selected, nil
}

// Only editorial metadata lives here. IDs, patterns, examples, argument
// shapes and matching cases come from the same contracts as the readers.
type storageGuide struct {
	family  stepFamily
	purpose map[string]string
}

func storageGuides() map[string]storageGuide {
	return map[string]storageGuide{
		"redis": {
			family: stepFamily{
				ID: "cache", Level: "optional", Keywords: "redis key cache expiry ttl report replay",
				Scope:   "Redis checks run in a registered Go suite. Use redis.New for replay or redis.NewRecords for named records. The CLI only checks offline.",
				Related: []string{"reports", "values"},
			},
			purpose: map[string]string{
				"redis.record":      "Check a replayed payment ID and the original absolute expiry.",
				"redis.absent":      "Confirm absence at this instant and record the server time.",
				"redis.present":     "Check presence, representation and expiry now.",
				"redis.match":       "Compare text or JSON with a fixture and check expiry.",
				"redis.waitAbsent":  "Wait for a confirmed absence within a deadline.",
				"redis.waitPresent": "Wait for a valid value and expiry within a deadline.",
				"redis.waitMatch":   "Wait for the expected text or JSON without repeating the action.",
				"redis.capture":     "Save one field from the verified record without reading again.",
			},
		},
		"postgresql": {
			family: stepFamily{
				ID: "query", Level: "optional", Keywords: "postgresql sql database rows select history",
				Scope:   "PostgreSQL checks run in a registered Go suite. Use postgresql.New for one row or postgresql.NewResults for complete results. The CLI only checks offline.",
				Related: []string{"result", "values"},
			},
			purpose: map[string]string{
				"postgresql.row":     "Compare exactly one row with a typed fixture.",
				"postgresql.rows":    "Compare all rows including empty results, order and duplicate counts.",
				"postgresql.wait":    "Wait for a complete matching result without repeating the action.",
				"postgresql.capture": "Save one field from the verified result without another SELECT.",
			},
		},
	}
}

// Reuse the suite's pattern compiler, duplicate checks and ambiguity rules.
// No provider package, connection or scenario hook is involved. The run
// command never selects these definitions, even when preflighting a feature.
type offlineCatalogue struct {
	owner string
	forms []stepport.Step
}

func (c offlineCatalogue) Name() string { return c.owner }

func (c offlineCatalogue) Register(r *stepport.Registry) error {
	for _, form := range c.forms {
		r.Step(form, func(context.Context, stepport.Arguments) error {
			return errors.New("offline catalogue requires a registered Go reader to execute")
		})
	}
	return nil
}

func readCatalogue(owner, data string, guide storageGuide) (offlineCatalogue, stepFamily, error) {
	var contract cataloguetest.Contract
	if err := json.Unmarshal([]byte(data), &contract); err != nil {
		return offlineCatalogue{}, stepFamily{}, err
	}
	if err := contract.Validate(owner); err != nil {
		return offlineCatalogue{}, stepFamily{}, err
	}
	meta := offlineCatalogue{owner: owner}
	family := guide.family
	for _, f := range contract.Forms() {
		// All current storage forms take only pattern slots. Fail closed
		// until the checker and editor support a new argument shape.
		if f.Argument != "" || guide.purpose[f.ID] == "" {
			return offlineCatalogue{}, stepFamily{}, fmt.Errorf("unsupported form %s", f.ID)
		}
		family.Steps = append(family.Steps, f.ID)
		meta.forms = append(meta.forms, stepport.Step{
			ID: f.ID, Pattern: f.Pattern, Example: f.Example, Usage: guide.purpose[f.ID],
		})
	}
	if len(family.Steps) != len(guide.purpose) {
		return offlineCatalogue{}, stepFamily{}, errors.New("incomplete storage catalogue")
	}
	return meta, family, nil
}

func (c catalogues) install(suite *stepport.Suite) ([]stepFamily, error) {
	if len(c) == 0 {
		return nil, nil
	}
	guides := storageGuides()
	var families []stepFamily
	for _, owner := range c {
		ext, family, err := readCatalogue(owner, spec.StorageCatalogue(owner), guides[owner])
		if err != nil {
			return nil, err
		}
		suite.Use(ext)
		families = append(families, family)
	}
	return families, nil
}

func isStorageStep(id string) bool {
	return strings.HasPrefix(id, "redis.") || strings.HasPrefix(id, "postgresql.")
}
