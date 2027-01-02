package inventory_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/s3"
)

func (tr *trial) suite() *stepport.Suite {
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(httpclient.New(), s3.New(s3.Config{
		Reader: tr.reader, Bucket: "inventory-exports", Prefix: tr.prefix,
		MaxBytes: 1024, ConfirmMissing: true,
	}, s3.Binding{Name: "stock", Template: "snapshots/north.csv"}))
	return suite
}

func TestInventory(t *testing.T) {
	t.Run("standalone", func(t *testing.T) {
		startTrial(t, "ok").suite().Run(t)
	})
	for _, tc := range []struct {
		name, direct, mode      string
		stepFailure, sdkFailure string
	}{
		{"existing", "direct", "ok", "", ""},
		{"prefix", "directPrefix", "prefix", "S3 wait attempt 1: indeterminate S3 read", "access denied"},
		{"corrupt", "directCorrupt", "corrupt", "S3 wait attempt 1: S3 body mismatch", "CSV mismatch"},
		{"metadata", "directMetadata", "metadata", "S3 wait attempt 1: S3 metadata mismatch", "batch mismatch"},
		{"denied", "directDenied", "denied", "S3 wait attempt 1: indeterminate S3 read", "access denied"},
		{"cancel", "directCancel", "cancel", "context canceled", "context canceled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			startTrial(t, tc.mode).runGodog(t, tc.stepFailure)
		})
		t.Run(tc.direct, func(t *testing.T) {
			startTrial(t, tc.mode).runDirect(t, tc.sdkFailure)
		})
	}
}

const waitStep = `the S3 object "stock" should match "stock.json" within "3s"`

// The CLI and standalone runner use only public steps. The existing suite
// adds its own check after the lookup. A negative control ends at the read:
// later steps on a canceled context can obscure the first error in Godog.
func (tr *trial) runGodog(t *testing.T, want string) {
	t.Helper()
	suite := tr.suite()
	feature, err := os.ReadFile("features/export.feature")
	if err != nil || suite.Validate() != nil {
		t.Fatal("invalid inventory suite")
	}
	if want == "" {
		feature = append(feature, "    And the batch belongs to the north warehouse\n"...)
	} else {
		before, _, ok := bytes.Cut(feature, []byte(waitStep))
		if !ok {
			t.Fatal("missing inventory comparison")
		}
		feature = append(before, waitStep+"\n"...)
	}
	var output bytes.Buffer
	var checked bool
	runner := godog.TestSuite{
		Name: "inventory",
		Options: &godog.Options{
			DefaultContext: tr.ctx, Strict: true, Concurrency: 1,
			Format: "progress,junit", Output: &output, NoColors: true,
			FeatureContents: []godog.Feature{{Name: "export.feature", Contents: feature}},
		},
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			suite.Register(sc)
			sc.Step("^the batch belongs to the north warehouse$", func(ctx context.Context) error {
				scenario, ok := stepport.FromContext(ctx)
				if !ok {
					return errors.New("missing inventory scenario")
				}
				if id, ok := scenario.Get("batchId"); !ok || id != "lot-42" {
					return errors.New("unexpected north warehouse batch")
				}
				checked = true
				return nil
			})
		},
	}
	status := runner.Run()
	if checked != (want == "") || (want == "context canceled") != (tr.ctx.Err() == context.Canceled) {
		t.Fatal("unexpected custom step or cancellation outcome")
	}
	tr.checkReports(t, output.String(), status, want)
}

// Inspect both formats in memory without repeating the POST or printing raw diagnostics.
func (tr *trial) checkReports(t *testing.T, output string, status int, want string) {
	t.Helper()
	privateValues := []string{tr.url, tr.prefix, "inventory-exports", "stock-reader-", "private-inventory", "A17", "lot-42"}
	for _, private := range append(privateValues, tr.private...) {
		if strings.Contains(output, private) {
			t.Fatal("inventory report exposed private data")
		}
	}
	if regexp.MustCompile(`(?i)[0-9a-f]{64}|authorization|x-amz-|127\.0\.0\.1:`).MatchString(output) {
		t.Fatal("inventory report exposed a digest, endpoint or header")
	}
	progress, document, ok := strings.Cut(output, xml.Header)
	var report struct {
		Failures int `xml:"failures,attr"`
		Cases    []struct {
			Status   string `xml:"status,attr"`
			Failures []struct {
				Message string `xml:"message,attr"`
			} `xml:"failure"`
		} `xml:"testsuite>testcase"`
	}
	if !ok || progress == "" || xml.Unmarshal([]byte(document), &report) != nil || len(report.Cases) != 1 {
		t.Fatal("expected progress and one inventory JUnit case")
	}
	tc := report.Cases[0]
	if want == "" {
		if status != 0 || report.Failures != 0 || tc.Status != "passed" || len(tc.Failures) != 0 {
			t.Fatal("inventory scenario failed")
		}
		return
	}
	message := "s3.waitMatch: " + want
	if status != 1 || report.Failures != 1 || tc.Status != "failed" || len(tc.Failures) != 1 ||
		tc.Failures[0].Message != "Step "+waitStep+": "+message || !strings.Contains(progress, "Error: "+message+"\n") {
		t.Fatalf("expected one controlled failure reporting %s", message)
	}
}
