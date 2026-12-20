package httpmock

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
)

// This extension only exists in the test binary. Keep the normal CLI,
// registration and payment features unchanged.
type capturePilot struct{}

func (capturePilot) Name() string { return "capturepilot" }

func (capturePilot) Register(r *stepport.Registry) error {
	r.Step(stepport.Step{
		ID: "capturepilot.save", Pattern: "I save values from HTTP mock {string} request matching {string} as {string}",
		Usage:   "Save fields from one matching request as a single object.",
		Example: `I save values from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selection"`,
	}, capturePilotSave)
	return nil
}

func capturePilotSave(ctx context.Context, args stepport.Arguments) error {
	if args.Table == nil || args.DocString != nil || len(args.Table.Rows) < 2 {
		return errors.New("expected a capture table with data rows")
	}
	rows := args.Table.Rows
	header := rows[0].Cells
	if len(header) != 3 || header[0].Value != "source" || header[1].Value != "selector" || header[2].Value != "key" {
		return errors.New("expected source, selector and key columns")
	}
	calls, matches, err := matchRequests(ctx, stepport.Arguments{Values: args.Values[:2]})
	if err != nil {
		return errors.New("cannot inspect the matching requests")
	}
	if len(matches) != 1 {
		return fmt.Errorf("expected one matching request, got %d", len(matches))
	}
	request := calls[matches[0]]
	values := make(map[string]any)
	for i, row := range rows[1:] {
		if len(row.Cells) != 3 {
			return fmt.Errorf("capture row %d: expected three cells", i+1)
		}
		source, selector, key := row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value
		if _, exists := values[key]; exists || key == "" || strings.TrimSpace(key) != key || strings.ContainsAny(key, ".[]") {
			return fmt.Errorf("capture row %d: expected a unique field key", i+1)
		}
		switch source {
		case "header":
			values[key], err = requestHeader(request, selector)
		case "field":
			values[key], err = request.field(selector)
		default:
			return fmt.Errorf("capture row %d: expected header or field", i+1)
		}
		if err != nil {
			return fmt.Errorf("capture row %d: expected one %s value", i+1, source)
		}
	}
	// Set validates the destination and copies the entire object before
	// replacing it, including when the scenario already has this key.
	sc, _ := stepport.FromContext(ctx)
	if err := sc.Set(args.Values[2], values); err != nil {
		return errors.New("cannot save the capture object")
	}
	return nil
}

//go:embed testdata/capture.feature
var capturePilotExamples string

func capturePilotBlock(t *testing.T, name string) string {
	t.Helper()
	_, rest, found := strings.Cut(strings.ReplaceAll(capturePilotExamples, "\r\n", "\n"), "  Scenario: "+name+"\n")
	block, _, _ := strings.Cut(rest, "\n\n")
	if !found || block == "" {
		t.Fatalf("missing example %s", name)
	}
	return strings.TrimSuffix(block, "\n")
}

func capturePilotSuite() *stepport.Suite {
	s := stepport.New(stepport.WithConfig("stepport.yaml"))
	s.Use(httpclient.New(), New(), capturePilot{})
	return s
}

func TestCapturePilotLive(t *testing.T) {
	if os.Getenv("STEPPORT_PILOTS") != "1" {
		t.Skip("use scripts/run_payment.py --pilots with the disposable stack")
	}
	t.Chdir("../acceptance")
	for _, pair := range []struct{ id, path string }{{"P10", "features/resilience.feature"}, {"P29", "features/mocks.feature"}} {
		t.Run(pair.id, func(t *testing.T) {
			data, err := os.ReadFile(pair.path)
			if err != nil {
				t.Fatal(err)
			}
			feature := strings.ReplaceAll(string(data), "\r\n", "\n")
			old := capturePilotBlock(t, pair.id+" original")
			if strings.Count(feature, old) != 1 {
				t.Fatal("expected the original block exactly once")
			}
			feature = strings.Replace(feature, old, capturePilotBlock(t, pair.id+" pilot"), 1)
			if pair.id == "P29" {
				if strings.Count(feature, "${selectedAmount}") != 1 {
					t.Fatal("expected one use of the selected amount")
				}
				feature = strings.Replace(feature, "${selectedAmount}", "${selection.amount}", 1)
			}
			s := capturePilotSuite()
			var report bytes.Buffer
			var ran int
			var state *stepport.Scenario
			code := godog.TestSuite{
				ScenarioInitializer: func(sc *godog.ScenarioContext) {
					s.Register(sc)
					sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
						ran++
						state, _ = stepport.FromContext(ctx)
						return ctx, nil
					})
				},
				Options: &godog.Options{
					Tags: "@" + pair.id, Strict: true, Format: "progress", NoColors: true, Output: &report,
					FeatureContents: []godog.Feature{{Name: pair.path, Contents: []byte(feature)}},
				},
			}.Run()
			if ran != 1 || state == nil || code != 0 {
				t.Fatalf("expected one successful pilot, got %d runs with exit %d: %s", ran, code, report.String())
			}
			if pair.id == "P29" {
				channel, e1 := state.Resolve("selection.channel")
				amount, e2 := state.Resolve("selection.amount")
				if e1 != nil || e2 != nil || channel != "mobile" || amount != json.Number("1250") {
					t.Fatal("P29 did not preserve the selected channel and numeric amount")
				}
			}
		})
	}
}
