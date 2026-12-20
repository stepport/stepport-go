package httpmock

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
)

// Register only in the pilot suite. A row describes a position in the entire
// activation. Blank timing cells omit a comparison, never a recorded reply.
type pilotAttempts struct{}

func (pilotAttempts) Name() string { return "attemptpilot" }

func (pilotAttempts) Register(r *stepport.Registry) error {
	r.Step(stepport.Step{
		ID: "attemptpilot.rows", Pattern: "the HTTP mock {string} should have these completed attempts",
		Usage:   "Compare one ordered snapshot with the entire table.",
		Example: `the HTTP mock "customer-recovers" should have these completed attempts`,
	}, pilotAttemptStep)
	return nil
}

const pilotAttemptColumns = 6

type pilotAttemptRow [pilotAttemptColumns]string

func pilotAttemptHeader() pilotAttemptRow {
	return pilotAttemptRow{"attempt", "status", "service min", "service max", "gap min", "gap max"}
}

func pilotAttemptStep(ctx context.Context, args stepport.Arguments) error {
	if args.Table == nil || len(args.Table.Rows) < 2 || args.DocString != nil {
		return errors.New("expected a header and at least one attempt")
	}
	rows := make([]pilotAttemptRow, len(args.Table.Rows))
	for i, row := range args.Table.Rows {
		if len(row.Cells) != pilotAttemptColumns {
			return fmt.Errorf("table line %d: expected six columns", i+1)
		}
		for j, cell := range row.Cells {
			rows[i][j] = cell.Value
		}
	}
	if rows[0] != pilotAttemptHeader() {
		return errors.New("expected attempt, status, service min, service max, gap min, gap max")
	}
	args.Table = nil
	source, err := attemptJournal(ctx, args)
	if err != nil {
		return errors.New("enable an HTTP mock with an attempt journal first")
	}
	return pilotAttemptCheck(ctx, source, rows[1:])
}

func (row pilotAttemptRow) validate(n int) error {
	if row[0] != strconv.Itoa(n) {
		return errors.New("attempt: use consecutive rows starting at one")
	}
	status, err := strconv.Atoi(row[1])
	if err != nil || status < 100 || status > 599 || len(row[1]) != 3 {
		return errors.New("status: expected 100 to 599")
	}
	var lower time.Duration
	for column := 2; column < len(row); column++ {
		if row[column] == "" {
			continue
		}
		name := pilotAttemptHeader()[column]
		if n == 1 && column >= 4 {
			return fmt.Errorf("%s: no previous attempt", name)
		}
		d, err := time.ParseDuration(row[column])
		if err != nil || d < 0 || d%time.Millisecond != 0 {
			return fmt.Errorf("%s: use a nonnegative duration in whole milliseconds", name)
		}
		if column%2 == 0 {
			lower = d
		} else if row[column-1] != "" && d < lower {
			return fmt.Errorf("%s: maximum below minimum", name)
		}
	}
	return nil
}

func pilotAttemptCheck(ctx context.Context, source attemptSource, rows []pilotAttemptRow) error {
	if len(rows) == 0 {
		return errors.New("expected at least one attempt")
	}
	for i, row := range rows {
		if err := row.validate(i + 1); err != nil {
			return fmt.Errorf("row %d: %w", i+1, err)
		}
	}
	calls, _, err := source.attempts(ctx, nil)
	if err != nil {
		return errors.New("complete attempt journal unavailable")
	}
	if len(calls) != len(rows) {
		return fmt.Errorf("expected exactly %d calls, got %d", len(rows), len(calls))
	}
	// orderAttempts may sort in place. Never change the provider's snapshot.
	calls = slices.Clone(calls)
	if err := orderAttempts(calls); err != nil {
		return err
	}
	checks := [...]attemptCheck{attemptStatus, serviceMinimum, serviceMaximum, spacingMinimum, spacingMaximum}
	for i, row := range rows {
		if !calls[i].completedReply() || calls[i].status < 100 || calls[i].status > 599 {
			return fmt.Errorf("row %d, attempt %d, status: completed reply unavailable", i+1, i+1)
		}
		for j, check := range checks {
			if row[j+1] == "" {
				continue
			}
			// Reuse the stable comparison rules, including the provider clock
			// and its exact millisecond precision. Do not print request data.
			if err := check.compare(nil, calls, i, []string{row[j+1]}); err != nil {
				return fmt.Errorf("row %d, attempt %d, %s: %w", i+1, i+1, pilotAttemptHeader()[j+1], err)
			}
		}
	}
	return nil
}

func TestAttemptPilotLive(t *testing.T) {
	if os.Getenv("STEPPORT_PILOTS") != "1" {
		t.Skip("use scripts/run_payment.py --pilots")
	}
	t.Chdir("../acceptance")
	// Measure submissions independently, including a possible unintended retry.
	target, err := url.Parse(os.Getenv("APP_URL"))
	if err != nil || target.Scheme != "http" || target.Hostname() != "127.0.0.1" {
		t.Fatal("expected the disposable Playground on loopback")
	}
	var requests atomic.Int32
	proxy := httputil.NewSingleHostReverseProxy(target)
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "POST" || r.URL.RequestURI() != "/payments" {
			http.Error(w, "unexpected operation", http.StatusBadRequest)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	defer service.Close()
	t.Setenv("APP_URL", service.URL)
	s := stepport.New(stepport.WithConfig("stepport.yaml"))
	s.Use(httpclient.New(), New(), pilotAttempts{})
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"@recovered", "@exhausted", "@repeated"} {
		t.Run(tag, func(t *testing.T) {
			requests.Store(0)
			var report bytes.Buffer
			code := godog.TestSuite{
				ScenarioInitializer: s.Register,
				Options: &godog.Options{Paths: []string{"../httpmock/testdata/attempts.feature"}, Tags: tag, Strict: true,
					Format: "progress", NoColors: true, Output: &report},
			}.Run()
			if code != 0 {
				t.Fatalf("pilot %s failed: %s", tag, report.String())
			}
			want := int32(1)
			if tag == "@repeated" {
				want = 2
			}
			if got := requests.Load(); got != want {
				t.Fatalf("expected %d payment requests, got %d", want, got)
			}
		})
	}
}
