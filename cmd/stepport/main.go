// Command stepport helps write, check and run built-in HTTP scenarios.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/httpmock"
	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/fixture"
)

const usage = `Usage: stepport check [--catalogue NAMES] [--strict] [--config FILE] [--tags EXPR] [PATH...]
       stepport run [--details] [--format text|junit] [--config FILE] [--tags EXPR] [PATH...]
       stepport steps [--catalogue NAMES] [WORDS... | --id ID | --family FAMILY]
       stepport snippets [--catalogue NAMES] [--guided]
  --catalogue NAMES add postgresql, rabbitmq, redis or s3 offline (comma-separated or repeated flags)
                  execute optional steps in a registered Go suite
                  RabbitMQ observers read events, the send action publishes one command
  steps           browse available steps offline, e.g. stepport steps retry
  snippets        print VS Code snippets for the selected steps as JSON
  --guided        add action prefixes and complete health and payment features
  check           validate the selected steps offline
  --strict        check literal references and ranges, warn about runtime values
  run             validate and execute built-in HTTP steps sequentially
  --details       include safe failure details in stderr and JUnit
  --format FORMAT run output on stdout: text (default) or junit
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
	if len(args) > 0 {
		switch args[0] {
		case "steps":
			return runSteps(args[1:], stdout, stderr)
		case "snippets":
			return runSnippets(args[1:], stdout, stderr)
		}
	}
	if len(args) == 0 || (args[0] != "check" && args[0] != "run") {
		return write(stderr, usage, 2)
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	// Flag errors can repeat user input. Only print static usage on error.
	flags.SetOutput(io.Discard)
	config := flags.String("config", "stepport.yaml", "")
	tags := flags.String("tags", "~@expected-failure", "")
	format := "text"
	opts := validationOptions{warnings: stderr}
	if args[0] == "run" {
		flags.StringVar(&format, "format", "text", "")
		flags.BoolVar(&opts.details, "details", false, "")
	} else {
		flags.BoolVar(&opts.strict, "strict", false, "")
		flags.Func("catalogue", "", opts.catalogues.add)
	}
	err := flags.Parse(args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return write(stdout, usage, 0)
	}
	if err != nil || strings.TrimSpace(*config) == "" || !validTags(*tags) || (format != "text" && format != "junit") {
		return write(stderr, usage, 2)
	}
	paths := flags.Args()
	if len(paths) == 0 {
		paths = []string{"features"}
	}
	// Godog interprets file:line only when parsing from disk. Replaying
	// that file from memory would silently run the other scenarios too.
	if args[0] == "run" && hasLineFilter(paths) {
		return write(stderr, "stepport run: select scenarios with --tags instead of file:line\n", 2)
	}
	selected, err := prepareWithOptions(*config, *tags, paths, opts)
	var results []scenarioResult
	verb := "Checked"
	if err == nil && args[0] == "run" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		results, err = selected.execute(ctx)
		verb = "Passed"
	}
	var report *failureReport
	if opts.details && err != nil {
		report = detailedError(selected, results, err)
		err = report
	}
	if format == "junit" {
		if reportErr := writeJUnit(stdout, selected, results, err); reportErr != nil {
			// The destination error can include a sensitive path.
			if opts.details {
				if report == nil {
					report = sourceStep{}.report("write JUnit", diagnostic.Facts{Category: "output"}, "Check the report destination.")
				}
				report.OutputFailed = true
				err = report
			} else {
				err = errors.Join(err, errors.New("cannot write JUnit report"))
			}
		}
	}
	if err != nil {
		if opts.details {
			return write(stderr, err.Error()+"\n", 1)
		}
		return write(stderr, fmt.Sprintf("stepport %s: %v\n", args[0], err), 1)
	}
	if format == "junit" {
		return 0
	}
	summary := fmt.Sprintf("%s %s, %s.\n", verb, count(len(selected.scenarios), "scenario"), count(len(selected.steps), "step"))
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

type sourceStep struct {
	file string
	line int64
	id   string
	row  int64
}

type sourceScenario struct {
	file string
	line int64
}

type selection struct {
	suite     *stepport.Suite
	details   bool
	tags      string
	features  []godog.Feature
	scenarios []sourceScenario
	steps     []sourceStep
}

func hasLineFilter(paths []string) bool {
	lineFilter := regexp.MustCompile(`:[0-9]+$`)
	for _, path := range paths {
		if lineFilter.MatchString(path) {
			return true
		}
	}
	return false
}

func builtinSuite(options ...stepport.Option) *stepport.Suite {
	suite := stepport.New(options...)
	suite.Use(httpclient.New(), httpmock.New())
	return suite
}

func prepare(config, tags string, paths []string) (*selection, error) {
	return prepareWithOptions(config, tags, paths, validationOptions{})
}

type validationOptions struct {
	strict, details bool
	warnings        io.Writer
	catalogues      catalogues
}

func prepareWithOptions(config, tags string, paths []string, opts validationOptions) (*selection, error) {
	suite := builtinSuite(stepport.WithConfig(config))
	available := optionalCatalogues()
	if _, err := opts.catalogues.install(suite, available); err != nil {
		return nil, errors.New("cannot load optional step catalogues")
	}
	if err := suite.Validate(); err != nil {
		if opts.details {
			return nil, sourceStep{}.report("load configuration", diagnostic.Facts{Category: "configuration"}, "Check the YAML file and environment overrides.")
		}
		if opts.strict || len(opts.catalogues) != 0 {
			return nil, errors.New("configuration: check the YAML file and environment overrides")
		}
		return nil, fmt.Errorf("configuration: %w", err)
	}

	var checker *strictChecker
	if opts.strict || len(opts.catalogues) != 0 {
		var err error
		checker, err = newStrictChecker(config, suite, available)
		if err != nil {
			return nil, err
		}
		checker.strict = opts.strict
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
			return nil, fmt.Errorf("%s:%s:%s: invalid Gherkin syntax", m[1], m[2], m[3])
		}
		return nil, errors.New("cannot read or parse features, check paths and Gherkin syntax")
	}
	selected := &selection{suite: suite, tags: tags, details: opts.details}
	// Godog deduplicates identical URIs, but different spellings or links
	// to the same file can cause a payment to run twice. Line selections
	// remain available only for the offline check.
	var files []os.FileInfo
	checkDuplicates := len(features) > 1 && !hasLineFilter(paths)
	for _, feature := range features {
		if checkDuplicates {
			info, err := os.Stat(feature.Uri)
			if err != nil {
				return nil, fmt.Errorf("cannot verify feature file %q", feature.Uri)
			}
			for _, previous := range files {
				if os.SameFile(info, previous) {
					return nil, fmt.Errorf("duplicate feature file %q, select it only once", feature.Uri)
				}
			}
			files = append(files, info)
		}
		selected.features = append(selected.features, godog.Feature{Name: feature.Uri, Contents: feature.Content})
		for _, scenario := range feature.Pickles {
			if len(scenario.Steps) == 0 {
				line := feature.FindScenario(scenario.AstNodeIds[0]).Location.Line
				return nil, fmt.Errorf("%s:%d: scenario has no steps", feature.Uri, line)
			}
			// A compiled outline points to the Examples row, so each case
			// has a distinct location without publishing its expanded name.
			selected.scenarios = append(selected.scenarios, sourceScenario{feature.Uri, scenario.Location.Line})
			if checker != nil {
				checker.reset()
			}
			var row int64
			if len(scenario.AstNodeIds) > 1 {
				row = scenario.Location.Line
			}
			for _, step := range scenario.Steps {
				line := feature.FindStep(step.AstNodeIds[0]).Location.Line
				id, err := checkStep(suite, step, len(opts.catalogues) > 0)
				source := sourceStep{file: feature.Uri, line: line, id: id, row: row}
				if err != nil {
					if opts.details {
						return nil, source.validationReport()
					}
					if opts.strict || len(opts.catalogues) != 0 {
						return nil, fmt.Errorf("%s: %w", source.location(), err)
					}
					return nil, fmt.Errorf("%s:%d: %w", feature.Uri, line, err)
				}
				if checker != nil && (opts.strict || checker.optional[id] != nil) {
					issue := checker.check(id, step)
					if issue.message != "" {
						if !issue.deferred {
							return nil, fmt.Errorf("%s: %s: %s", source.location(), id, issue.message)
						}
						if _, err := fmt.Fprintf(opts.warnings, "stepport check: %s: %s: deferred: %s\n", source.location(), id, issue.message); err != nil {
							return nil, errors.New("cannot write warnings")
						}
					}
				}
				selected.steps = append(selected.steps, source)
			}
		}
	}
	if len(selected.scenarios) == 0 {
		return nil, errors.New("no scenarios selected")
	}
	return selected, nil
}

func (s sourceStep) location() string {
	location := fmt.Sprintf("%s:%d", s.file, s.line)
	if s.row != 0 {
		location += fmt.Sprintf(" (Examples row %d)", s.row)
	}
	return location
}

func checkStep(suite *stepport.Suite, step *godog.Step, optional bool) (string, error) {
	form, err := suite.Match(step.Text)
	if err != nil {
		// Match errors include the step text, which can contain literal data.
		if errors.Is(err, stepport.ErrAmbiguous) {
			if optional {
				return "", errors.New("ambiguous step in the selected catalogues")
			}
			return "", errors.New("ambiguous built-in step")
		}
		if optional {
			return "", errors.New("undefined step, check the pattern and --catalogue selection")
		}
		return "", errors.New("undefined step, only built-in steps are available")
	}
	return form.ID, checkArgument(form.ID, step)
}

func checkArgument(id string, step *godog.Step) error {
	arg := step.Argument
	switch id {
	case "httpclient.headers", "httpclient.query", "httpclient.cookies", "httpclient.openStream", "httpclient.form", "httpclient.multipart":
		if arg == nil || arg.DataTable == nil || len(arg.DataTable.Rows) < 2 {
			return fmt.Errorf("%s requires a Data Table with a header and data", id)
		}
		header := arg.DataTable.Rows[0].Cells
		columns := []string{"name", "value"}
		if id == "httpclient.multipart" {
			columns = []string{"name", "type", "value", "file"}
		}
		for i, key := range columns {
			if len(header) != len(columns) || header[i].Value != key {
				return fmt.Errorf("%s requires columns %s in that order", id, strings.Join(columns, ", "))
			}
		}
	case "httpclient.sendInline", "httpclient.concurrent", "httpmock.enableInline", "httpmock.define":
		if arg == nil || arg.DocString == nil || strings.TrimSpace(arg.DocString.MediaType) == "" {
			return fmt.Errorf("%s requires a Doc String with a media type", id)
		}
		format := fixture.Format(arg.DocString.MediaType)
		if format == "" {
			return fmt.Errorf("%s: unsupported Doc String media type", id)
		}
		if id != "httpclient.sendInline" && format != "json" && format != "yaml" {
			return fmt.Errorf("%s requires a JSON or YAML Doc String", id)
		}
	default:
		if arg != nil {
			return fmt.Errorf("%s does not accept a Data Table or Doc String", id)
		}
	}
	return nil
}
