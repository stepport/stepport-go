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
	return c.addFrom(raw, optionalCatalogues())
}

func (c *catalogues) addFrom(raw string, available map[string]catalogueDefinition) error {
	for owner := range strings.SplitSeq(raw, ",") {
		if _, ok := available[owner]; !ok || slices.Contains(*c, owner) {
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

// An offline check sees only validated pattern slots, never a live handler.
type optionalCheck func(*strictChecker, string, []string) strictIssue

// The contract supplies the grammar. The CLI supplies editorial metadata
// and the static checks specific to each owner.
type catalogueDefinition struct {
	contract           string
	family             stepFamily
	purpose            map[string]string
	check              optionalCheck
	usesFixtureOptions bool
}

func optionalCatalogues() map[string]catalogueDefinition {
	return map[string]catalogueDefinition{
		"s3": {
			contract: spec.S3Catalogue(),
			check:    checkS3,
			family: stepFamily{
				ID: "objects", Level: "optional", Keywords: "s3 aws object storage bucket key report",
				Scope:   "Use s3.New in a registered Go suite for one read per check. The CLI only checks offline.",
				Related: []string{"reports", "values"},
			},
			purpose: map[string]string{
				"s3.present": "Confirm a complete read at the exact bound key.",
				"s3.absent":  "Confirm absence at the exact bound key at this instant.",
			},
		},
		"rabbitmq": {
			contract:           spec.RabbitMQCatalogue(),
			check:              (*strictChecker).rabbitMQ,
			usesFixtureOptions: true,
			family: stepFamily{
				ID: "messaging", Level: "optional", Keywords: "rabbitmq amqp broker messaging",
				Scope:   "Use a registered Go suite with rabbitmq.New for read-only observations, rabbitmq.NewPublisher for commands or WithObserver for both. The CLI only checks offline.",
				Related: []string{"values", "window"},
			},
			purpose: map[string]string{
				"rabbitmq.observe": "Start a read-only event observer before the action.",
				"rabbitmq.match":   "Wait for one event matching the route, properties, headers and body together.",
				"rabbitmq.count":   "Check absence or detect duplicate deliveries over a complete window.",
				"rabbitmq.capture": "Save one field from a uniquely verified event without reading again.",
				"rabbitmq.send":    "Publish one command per explicit action and wait for confirmation. Check the consumer effect separately.",
			},
		},
		"redis": {
			contract:           spec.StorageCatalogue("redis"),
			check:              (*strictChecker).storage,
			usesFixtureOptions: true,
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
			contract: spec.StorageCatalogue("postgresql"),
			check:    (*strictChecker).storage,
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

// Both immediate checks take one literal name. Only the suite knows which
// binding, scenario variables and permissions apply to the object.
func checkS3(_ *strictChecker, _ string, values []string) strictIssue {
	if len(values) != 1 || !storageName.MatchString(values[0]) {
		return strictIssue{message: "expected an S3 binding name with 1 to 63 identifier characters"}
	}
	return strictIssue{deferred: true, message: "run the registered Go suite to verify the S3 binding and read the exact key"}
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
			return errors.New("offline catalogue requires a registered Go extension to execute")
		})
	}
	return nil
}

func (def catalogueDefinition) read(owner string) (offlineCatalogue, stepFamily, error) {
	var contract cataloguetest.Contract
	if err := json.Unmarshal([]byte(def.contract), &contract); err != nil {
		return offlineCatalogue{}, stepFamily{}, err
	}
	if err := contract.Validate(owner); err != nil {
		return offlineCatalogue{}, stepFamily{}, err
	}
	meta := offlineCatalogue{owner: owner}
	family := def.family
	for _, f := range contract.Forms() {
		// All installed optional forms take only pattern slots. Fail closed
		// until the checker and editor support a new argument shape.
		if f.Argument != "" || def.purpose[f.ID] == "" {
			return offlineCatalogue{}, stepFamily{}, fmt.Errorf("unsupported form %s", f.ID)
		}
		family.Steps = append(family.Steps, f.ID)
		meta.forms = append(meta.forms, stepport.Step{
			ID: f.ID, Pattern: f.Pattern, Example: f.Example, Usage: def.purpose[f.ID],
		})
	}
	if def.check == nil || family.ID == "" || len(family.Steps) != len(def.purpose) {
		return offlineCatalogue{}, stepFamily{}, errors.New("incomplete optional catalogue")
	}
	return meta, family, nil
}

func (c catalogues) install(suite *stepport.Suite, available map[string]catalogueDefinition) ([]stepFamily, error) {
	var families []stepFamily
	for _, owner := range c {
		ext, family, err := available[owner].read(owner)
		if err != nil {
			return nil, err
		}
		suite.Use(ext)
		families = append(families, family)
	}
	return families, nil
}
