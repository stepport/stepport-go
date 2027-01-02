//go:build acceptance

package s3_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
	"github.com/stepport/stepport-go/s3"
)

const (
	present         = `the S3 object "report" should be present`
	matchReport     = `the S3 object "report" should match "report.json"`
	waitReport      = matchReport + ` within "3s"`
	captureID       = `I save the S3 object "report" field "$.body.id" as "objectReportId"`
	captureMetadata = `I save the S3 object "report" field "$.metadata['report-id']" as "metadataReportId"`
	matchPopulated  = `the S3 object "report" should match "populated.json"`
	absent          = `the S3 object "report" should be absent`
	transportMarker = "private transport detail"
)

// Count actual requests at the extension's transport boundary. Independent
// probes and cleanup use separate clients and cannot satisfy these checks.
type reads struct {
	http.RoundTripper
	requests []string
	bodies   []*timedBody
	fault    string
	onClose  context.CancelFunc
}

type timedBody struct {
	io.Reader
	closer        io.Closer
	status        int
	start, closed time.Time
	onClose       context.CancelFunc
}

func (b *timedBody) Close() error {
	err := b.closer.Close()
	b.closed = time.Now()
	if b.onClose != nil {
		b.onClose()
	}
	return err
}

// Hold a real response open until the reader's deadline cancels the request.
type stalledRead struct{ context.Context }

func (r stalledRead) Read([]byte) (int, error) {
	<-r.Done()
	return 0, r.Err()
}

func (r *reads) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	r.requests = append(r.requests, req.Method+" "+req.URL.EscapedPath())
	if r.fault == "transport" {
		return nil, errors.New(transportMarker)
	}
	resp, err := r.RoundTripper.RoundTrip(req)
	if err == nil {
		body := &timedBody{Reader: resp.Body, closer: resp.Body, status: resp.StatusCode, start: start, onClose: r.onClose}
		switch r.fault {
		case "timeout":
			body.Reader = stalledRead{req.Context()}
		case "incomplete", "incomplete-missing":
			// Preserve the status and declared length. Drop the final byte
			// of the actual 200 object or 404 NoSuchKey XML response.
			if resp.ContentLength > 1 {
				body.Reader = io.LimitReader(resp.Body, resp.ContentLength-1)
			}
		}
		r.bodies = append(r.bodies, body)
		resp.Body = body
	}
	return resp, err
}

func TestS3Reports(t *testing.T) {
	f := newFixture(t, 5)
	var published, populated string
	// Only P102 creates payments. Run it after the empty reports.
	for _, name := range []string{"P99", "P100", "P101", "P103", "P104", "P102"} {
		c := reportCase{fixture: f, name: name, bucket: bucket, prefix: f.prefix}
		if !t.Run(name, func(t *testing.T) {
			c.run(t, "", "")
			switch name {
			case "P99":
				published = c.id
				f.counts(t, 1, 1)
			case "P103":
				f.counts(t, 3, 3)
			case "P104":
				f.counts(t, 4, 3)
			case "P102":
				populated = c.id
				f.counts(t, 5, 4)
			default:
				f.counts(t, 2, 2)
			}
		}) {
			return
		}
	}

	// Keep the real P99 result in place while checking a neighboring
	// missing key. All controls run without another application request.
	const indeterminate = "s3.absent: indeterminate S3 read"
	for _, tc := range []struct{ name, step, code, failure string }{
		{"neighbor", present, "NoSuchKey", "s3.present: S3 object absent"},
		{"present", absent, "", "s3.absent: S3 object present"},
		{"denied", absent, "AccessDenied", indeterminate},
		{"wrong-bucket", absent, "NoSuchBucket", indeterminate},
		{"invalid-binding", `the S3 object "unknown" should be absent`, "", "s3.absent: unregistered S3 binding"},
		{"transport", absent, "", indeterminate},
		{"timeout", absent, "", "s3.absent: context deadline exceeded"},
		{"incomplete", absent, "", indeterminate},
		{"incomplete-missing", absent, "NoSuchKey", indeterminate},
		{"wait-missing", waitReport, "NoSuchKey", "s3.waitMatch: S3 object absent after 8 attempts"},
		{"wait-wrong", waitReport, "", "s3.waitMatch: S3 wait attempt 1: S3 body mismatch"},
		{"wait-denied", waitReport, "AccessDenied", "s3.waitMatch: S3 wait attempt 1: indeterminate S3 read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := reportCase{fixture: f, name: tc.name, id: published, bucket: bucket, prefix: f.prefix}
			if tc.code == "NoSuchKey" {
				c.id += "-neighbor"
			}
			switch tc.name {
			case "wait-wrong":
				c.id = populated
			case "denied", "wait-denied":
				c.prefix = "runs/other/"
			case "wrong-bucket":
				c.bucket = "missing-bucket"
			case "transport", "timeout", "incomplete", "incomplete-missing":
				c.reads.fault = tc.name
			}
			if err := f.check(t.Context(), c.bucket, c.prefix, c.id, tc.code); err != nil {
				t.Fatal(err)
			}
			c.run(t, tc.step, tc.failure)
			if c.reads.fault != "" && c.reads.fault != "transport" {
				status := http.StatusOK
				if tc.code == "NoSuchKey" {
					status = http.StatusNotFound
				}
				bodies := c.reads.bodies
				if len(bodies) != 1 || bodies[0].status != status || bodies[0].closed.IsZero() {
					t.Fatal("expected one closed response from the controlled GET")
				}
			}
		})
	}
	t.Run("unexpected", func(t *testing.T) {
		// The original reports are intact, yet a fifth key must fail the
		// same inventory check used at cleanup. Remove only the extra copy.
		f.controlCopy(t, "unexpected", published, expectedReport(published, 0))
		f.verifyReports(t)
		if _, err := f.inventory(t.Context(), 4); !errors.Is(err, errUnexpectedObjects) {
			t.Fatal("unexpected scoped object went undetected")
		}
		f.counts(t, 5, 5)
	})
	f.integrityControls(t, populated, published)
	f.verifyReports(t)
	f.counts(t, 5, 4)
}

func (f *fixture) verifyReports(t *testing.T) {
	t.Helper()
	for id, expected := range f.reports {
		code := ""
		if expected == nil {
			code = "NoSuchKey"
		}
		if err := f.check(t.Context(), bucket, f.prefix, id, code); err != nil {
			t.Error(err)
		}
	}
}

type reportCase struct {
	*fixture
	fault                    *writeFault
	name, id, bucket, prefix string
	reads                    reads
	observations             []string
	waitStart                time.Time
	waitElapsed              time.Duration
	waitFirst, waitReads     int
	expiryID, nextID         string
	expiryStart              time.Time
}

func (c *reportCase) run(t *testing.T, control, want string) {
	t.Helper()
	timeout := 10 * time.Second
	if c.name == "P105" {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	if c.name == "cancelled" {
		// Cancel on the first actual response close, before any retry.
		c.reads.onClose = cancel
	}
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	cfg := s3.Config{
		Reader: c.client(t, "reader", &c.reads), Bucket: c.bucket, Prefix: c.prefix,
		MaxBytes: 64 << 10, ConfirmMissing: true,
	}
	suite.Use(httpclient.New(), s3.New(cfg, reportBindings()...))
	if suite.Validate() != nil {
		t.Fatal("invalid S3 report suite")
	}
	var output bytes.Buffer
	options := &godog.Options{
		Format: "progress,junit", Output: &output, NoColors: true, DefaultContext: ctx, Strict: true, Concurrency: 1,
	}
	if c.fault != nil {
		options.FeatureContents = []godog.Feature{{Name: "fault.feature", Contents: []byte(c.fault.feature())}}
	} else if control == "" {
		options.Paths, options.Tags = []string{"features/reports.feature"}, "@"+c.name
	} else {
		feature := "Feature: S3 controls\n  Scenario: Reject incorrect evidence\n    Then " + control + "\n"
		options.FeatureContents = []godog.Feature{{Name: "control.feature", Contents: []byte(feature)}}
	}
	var runs int
	var failure, history error
	runner := godog.TestSuite{
		Name: "s3-reports", Options: options,
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			suite.Register(sc)
			sc.StepContext().Before(func(ctx context.Context, step *godog.Step) (context.Context, error) {
				if step.Text == waitReport || step.Text == waitHeld {
					c.waitFirst = len(c.reads.requests)
					c.waitStart = time.Now()
				}
				return ctx, nil
			})
			sc.StepContext().After(func(ctx context.Context, step *godog.Step, status godog.StepResultStatus, err error) (context.Context, error) {
				if step.Text == waitReport || step.Text == waitHeld {
					c.waitElapsed = time.Since(c.waitStart)
					c.waitReads = len(c.reads.requests) - c.waitFirst
					if err := c.checkWait(); err != nil {
						t.Error(err)
					}
				}
				if control != "" || status != godog.StepPassed {
					return ctx, nil
				}
				return c.afterStep(ctx, step)
			})
			if control != "" {
				sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
					state, _ := stepport.FromContext(ctx)
					if control == matchNext {
						return ctx, state.Set("nextId", c.id)
					}
					return ctx, state.Set("reportId", c.id)
				})
			}
			sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
				runs++
				failure, history = err, c.history(ctx)
				return ctx, nil
			})
		},
	}
	status := runner.Run()
	// Count only the extension's GETs. Some subtests run multiple scenarios.
	c.readerAttempts += len(c.reads.requests)
	if c.reads.fault == "transport" {
		c.injected += len(c.reads.requests) // Failed before dispatch.
	}
	c.verifyDiagnostics(t, output.String(), control, want)
	if runs != 1 {
		t.Fatalf("expected one S3 report scenario, got %d", runs)
	}
	if history != nil {
		t.Error(history)
	}
	if want == "" {
		if status != 0 || failure != nil {
			t.Fatalf("report scenario or independent check failed after %d S3 requests", len(c.reads.requests))
		}
	} else if status != 1 || failure == nil || failure.Error() != want {
		t.Fatalf("expected controlled failure %q", want)
	}
}

func (c *reportCase) saveID(state *stepport.Scenario, variable string, dest *string) error {
	value, _ := state.Get(variable)
	id, _ := value.(string)
	if _, seen := c.reports[id]; seen || !regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$").MatchString(id) {
		return errors.New("expected a fresh report ID")
	}
	*dest = id
	c.reports[id] = nil
	return nil
}

func (c *reportCase) afterStep(ctx context.Context, step *godog.Step) (context.Context, error) {
	if c.fault != nil {
		return ctx, c.afterFault(ctx, step.Text)
	}
	if c.name == "P105" {
		return ctx, c.afterDelayed(ctx, step.Text)
	}
	state, _ := stepport.FromContext(ctx)
	raw, _ := state.Get("reportId")
	id, _ := raw.(string)
	switch step.Text {
	case `I save the HTTP response field "$.id" as "reportId"`:
		if err := c.saveID(state, "reportId", &c.id); err != nil {
			return ctx, err
		}
		switch c.name {
		case "P101":
			// Failed before publication.
		case "P102":
			c.reports[id] = expectedReport(id, 2)
		default:
			c.reports[id] = expectedReport(id, 0)
		}
	case present, absent, matchReport, matchPopulated, waitReport:
		location, _ := state.Get("statusURL")
		if c.id == "" || id != c.id || location != "/reports/"+c.id {
			return ctx, errors.New("lost original report ID or Location")
		}
		c.observations = append(c.observations, fmt.Sprintf("%d %s", len(httpclient.History(ctx)), step.Text))
		code := ""
		if step.Text == absent {
			code = "NoSuchKey"
		}
		if err := c.check(ctx, bucket, c.prefix, c.id, code); err != nil {
			return ctx, err
		}
		if c.name == "P104" && step.Text == matchReport {
			// Remove the independently verified object before either capture.
			// A second extension GET would now see only NoSuchKey.
			if err := c.deleteAndVerify(ctx, c.prefix, c.id); err != nil {
				return ctx, err
			}
			c.reports[c.id] = nil
		}
	case captureID, captureMetadata:
		variable := "objectReportId"
		if step.Text == captureMetadata {
			variable = "metadataReportId"
		}
		value, _ := state.Get(variable)
		location, _ := state.Get("statusURL")
		if c.id == "" || id != c.id || location != "/reports/"+c.id || value != c.id ||
			c.reports[c.id] != nil || len(c.reads.requests) != 1 {
			return ctx, errors.New("unexpected capture after independent removal")
		}
		c.observations = append(c.observations, fmt.Sprintf("%d %s", len(httpclient.History(ctx)), step.Text))
	}
	return ctx, nil
}

func (c *reportCase) history(ctx context.Context) error {
	// History records only the terminal GET from the Location poll.
	var got, want, observations []string
	for _, call := range httpclient.History(ctx) {
		got = append(got, fmt.Sprintf("%s %d", call.Method, call.Status))
	}
	if c.fault != nil {
		return c.faultHistory(got)
	}
	switch c.name {
	case "P99":
		want, observations = []string{"POST 202", "GET 200"}, []string{"2 " + present}
	case "P100":
		want = []string{"POST 202", "GET 200", "PUT 204", "GET 200"}
		observations = []string{"2 " + absent, "4 " + matchReport}
	case "P101":
		want, observations = []string{"POST 202", "GET 200"}, []string{"2 " + absent}
	case "P102":
		want = []string{"POST 201", "POST 201", "POST 202", "GET 200"}
		observations = []string{"4 " + matchPopulated}
	case "P103":
		want, observations = []string{"POST 202", "GET 200"}, []string{"1 " + waitReport}
	case "P104":
		want = []string{"POST 202", "GET 200", "GET 200"}
		observations = []string{"2 " + matchReport, "2 " + captureID, "2 " + captureMetadata}
	case "P105":
		want = []string{"POST 201", "POST 201", "POST 202", "POST 201", "POST 202", "GET 200",
			"PUT 204", "GET 200", "GET 200", "PUT 409", "GET 200", "GET 200", "POST 202", "GET 200", "GET 200", "PUT 409"}
		observations = []string{"3 " + absent, "5 " + absentExpiry, "6 " + absent, "7 " + waitHeld,
			"7 " + captureID, "12 " + absentExpiry, "14 " + matchNext, "16 " + absentExpiry}
	}
	reads := []string{"GET /" + c.bucket + "/" + key(c.prefix, c.id)}
	switch c.name {
	case "P100":
		reads = append(reads, reads[0])
	case "invalid-binding":
		reads = nil
	case "P103":
		reads = slices.Repeat(reads, c.waitReads)
	case "wait-missing", "missing":
		reads = slices.Repeat(reads, 8)
	case "P105":
		expiry := "GET /" + c.bucket + "/" + key(c.prefix, c.expiryID)
		next := "GET /" + c.bucket + "/" + key(c.prefix, c.nextID)
		reads = slices.Concat([]string{reads[0], expiry, reads[0]}, slices.Repeat(reads, c.waitReads), []string{expiry, next, expiry})
	}
	if !slices.Equal(got, want) || !slices.Equal(c.observations, observations) || !slices.Equal(c.reads.requests, reads) {
		return errors.New("unexpected HTTP or S3 observation sequence")
	}
	return nil
}

func (c *reportCase) checkWait() error {
	// Allow 500 ms for hooks and scheduling outside the runtime's hard deadline.
	if c.waitReads < 1 || c.waitReads > 8 || len(c.reads.bodies) != len(c.reads.requests) ||
		c.waitElapsed <= 0 || c.waitElapsed > 3500*time.Millisecond {
		return errors.New("S3 wait outside its request or time budget")
	}
	bodies := c.reads.bodies[c.waitFirst:]
	for i, body := range bodies {
		if body.start.Before(c.waitStart) || body.closed.Before(body.start) || body.closed.Sub(c.waitStart) >= 3*time.Second {
			return errors.New("S3 response was not closed within the wait")
		}
		if i > 0 && body.start.Sub(bodies[i-1].closed) < 100*time.Millisecond {
			return errors.New("S3 wait repeated a read too soon after closing the previous response")
		}
	}
	return nil
}
