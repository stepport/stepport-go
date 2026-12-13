// Command stepport checks built-in HTTP scenarios without running them.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
	"github.com/stepport/stepport-go/internal/fixture"
)

const usage = `Usage: stepport check [--config FILE] [--tags EXPR] [PATH...]
Check built-in HTTP step patterns and arguments without executing scenarios.
  --config FILE   StepPort YAML file (default stepport.yaml)
  --tags EXPR     select scenarios (default ~@expected-failure)
                  e.g. "@P01,@P02" or "@payments && ~@slow"
  PATH            feature file or directory (default features)
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return write(stdout, usage, 0)
	}
	if len(args) == 0 || args[0] != "check" {
		return write(stderr, usage, 2)
	}
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	// Flag errors can repeat user input. Only print static usage on error.
	flags.SetOutput(io.Discard)
	config := flags.String("config", "stepport.yaml", "")
	tags := flags.String("tags", "~@expected-failure", "")
	err := flags.Parse(args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return write(stdout, usage, 0)
	}
	if err != nil || strings.TrimSpace(*config) == "" || !validTags(*tags) {
		return write(stderr, usage, 2)
	}
	paths := flags.Args()
	if len(paths) == 0 {
		paths = []string{"features"}
	}
	scenarios, steps, err := check(*config, *tags, paths)
	if err != nil {
		return write(stderr, fmt.Sprintln("stepport check:", err), 1)
	}
	summary := fmt.Sprintf("Checked %s, %s.\n", count(scenarios, "scenario"), count(steps, "step"))
	return write(stdout, summary, 0)
}

func write(w io.Writer, message string, status int) int {
	if _, err := io.WriteString(w, message); err != nil && status == 0 {
		return 1
	}
	return status
}

func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

// Godog v0.16 assumes every term is nonempty after stripping '@'.
// Guard its parser while leaving tag matching and inheritance to Godog.
func validTags(expr string) bool {
	term := regexp.MustCompile(`^~?@?[\pL\pN_:.+/-]+$`)
	for group := range strings.SplitSeq(expr, ",") {
		for tag := range strings.SplitSeq(group, "&&") {
			if !term.MatchString(strings.TrimSpace(tag)) {
				return false
			}
		}
	}
	return true
}

func check(config, tags string, paths []string) (int, int, error) {
	suite := stepport.New(stepport.WithConfig(config))
	suite.Use(httpclient.New(), httpmock.New())
	if err := suite.Validate(); err != nil {
		return 0, 0, fmt.Errorf("configuration: %w", err)
	}

	// RetrieveFeatures compiles backgrounds and outline rows without a runner
	// initializer. Never register scenario hooks or invoke step handlers here.
	features, err := (godog.TestSuite{Options: &godog.Options{
		Paths: paths, Tags: tags,
	}}).RetrieveFeatures()
	if err != nil {
		// Godog flattens parser errors to text. Keep only the file and first
		// location when available, never the source line or token values.
		location := regexp.MustCompile(`^([^\r\n]+) - Parser errors:\n\(([0-9]+):([0-9]+)\)`)
		if m := location.FindStringSubmatch(err.Error()); m != nil {
			return 0, 0, fmt.Errorf("%s:%s:%s: invalid Gherkin syntax", m[1], m[2], m[3])
		}
		return 0, 0, errors.New("cannot read or parse features, check paths and Gherkin syntax")
	}
	var scenarios, steps int
	for _, feature := range features {
		for _, scenario := range feature.Pickles {
			if len(scenario.Steps) == 0 {
				line := feature.FindScenario(scenario.AstNodeIds[0]).Location.Line
				return 0, 0, fmt.Errorf("%s:%d: scenario has no steps", feature.Uri, line)
			}
			scenarios++
			for _, step := range scenario.Steps {
				if err := checkStep(suite, step); err != nil {
					line := feature.FindStep(step.AstNodeIds[0]).Location.Line
					return 0, 0, fmt.Errorf("%s:%d: %w", feature.Uri, line, err)
				}
				steps++
			}
		}
	}
	if scenarios == 0 {
		return 0, 0, errors.New("no scenarios selected")
	}
	return scenarios, steps, nil
}

func checkStep(suite *stepport.Suite, step *godog.Step) error {
	form, err := suite.Match(step.Text)
	if err != nil {
		// Match errors include the step text, which can contain literal data.
		if errors.Is(err, stepport.ErrAmbiguous) {
			return errors.New("ambiguous built-in step")
		}
		return errors.New("undefined step, only built-in steps are available")
	}
	arg := step.Argument
	switch form.ID {
	case "httpclient.headers", "httpclient.query", "httpclient.cookies":
		if arg == nil || arg.DataTable == nil || len(arg.DataTable.Rows) < 2 {
			return fmt.Errorf("%s requires a Data Table with a header and data", form.ID)
		}
		header := arg.DataTable.Rows[0].Cells
		if len(header) != 2 || header[0].Value != "name" || header[1].Value != "value" {
			return fmt.Errorf("%s requires columns name, value in that order", form.ID)
		}
	case "httpclient.sendInline", "httpmock.enableInline", "httpmock.define":
		if arg == nil || arg.DocString == nil || strings.TrimSpace(arg.DocString.MediaType) == "" {
			return fmt.Errorf("%s requires a Doc String with a media type", form.ID)
		}
		format := fixture.Format(arg.DocString.MediaType)
		if format == "" {
			return fmt.Errorf("%s: unsupported Doc String media type", form.ID)
		}
		if form.ID != "httpclient.sendInline" && format != "json" && format != "yaml" {
			return fmt.Errorf("%s requires a JSON or YAML Doc String", form.ID)
		}
	default:
		if arg != nil {
			return fmt.Errorf("%s does not accept a Data Table or Doc String", form.ID)
		}
	}
	return nil
}
