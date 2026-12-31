//go:build acceptance

package s3_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
)

const (
	waitHeld     = matchPopulated + ` within "3s"`
	absentExpiry = `the S3 object "expiring" should be absent`
	matchNext    = `the S3 object "next" should match "three.json"`
)

// Use an empty payment store and leave both successful reports in place
// throughout the controls. Only the first hold and the next job may publish.
func TestS3Delayed(t *testing.T) {
	f := newFixture(t, 2)
	jobs := reportCase{fixture: f, name: "P105", bucket: bucket, prefix: f.prefix}
	if !t.Run("P105", func(t *testing.T) {
		jobs.run(t, "", "")
		f.counts(t, 2, 2)
	}) {
		return
	}

	const mismatch = "s3.waitMatch: S3 wait attempt 1: S3 body mismatch"
	for _, tc := range []struct{ name, failure string }{
		{"stale-id", mismatch},
		{"recomputed-count", mismatch},
		{"unrelated", "s3.waitMatch: S3 wait attempt 1: S3 metadata mismatch"},
		{"missing", "s3.waitMatch: S3 object absent after 8 attempts"},
		{"cancelled", "s3.waitMatch: context canceled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := reportCase{fixture: f, name: tc.name, bucket: bucket, id: jobs.id, prefix: f.prefix}
			sample := expectedReport(jobs.id, 2)
			switch tc.name {
			case "stale-id":
				sample.body = expectedReport(jobs.expiryID, 2).body
			case "recomputed-count":
				sample.body = expectedReport(jobs.id, 3).body
			case "unrelated":
				sample = expectedReport(jobs.nextID, 3)
			case "missing", "cancelled":
				// The expired hold has a real 202 but no publication.
				c.id = jobs.expiryID
				if err := f.check(t.Context(), bucket, c.prefix, c.id, "NoSuchKey"); err != nil {
					t.Fatal(err)
				}
			}
			if c.id == jobs.id {
				c.prefix = f.controlCopy(t, tc.name, c.id, sample)
			}
			c.run(t, waitHeld, tc.failure)
		})
	}
	f.verifyReports(t)
	f.counts(t, 2, 2)
}

func (c *reportCase) afterDelayed(ctx context.Context, step string) error {
	state, _ := stepport.FromContext(ctx)
	id, variable, location := c.id, "reportId", "statusURL"
	code, attempts := "", 1
	switch step {
	case `I name the next HTTP request "expiry"`:
		c.expiryStart = time.Now()
		return nil
	case `I save the HTTP response field "$.id" as "reportId"`:
		if err := c.saveID(state, "reportId", &c.id); err != nil {
			return err
		}
		c.reports[c.id] = expectedReport(c.id, 2)
		return nil
	case `I save the HTTP response field "$.id" as "expiryId"`:
		return c.saveID(state, "expiryId", &c.expiryID)
	case `I save the HTTP response field "$.id" as "nextId"`:
		if err := c.saveID(state, "nextId", &c.nextID); err != nil {
			return err
		}
		c.reports[c.nextID] = expectedReport(c.nextID, 3)
		return nil
	case absent:
		code, attempts = "NoSuchKey", 0
	case absentExpiry:
		id, variable, location = c.expiryID, "expiryId", "expiryURL"
		code, attempts = "NoSuchKey", 0
	case matchNext:
		id, variable, location = c.nextID, "nextId", "nextURL"
	case waitHeld:
		// Independently check the exact two-payment snapshot below.
	case captureID:
		value, _ := state.Get("objectReportId")
		if value != c.id || len(c.reads.requests) != c.waitFirst+c.waitReads {
			return errors.New("capture lost the held report or made another request")
		}
	case `I poll the HTTP Location until "$.status" changes from "PENDING" to "FAILED" within "8s"`:
		if c.expiryStart.IsZero() || time.Since(c.expiryStart) < 6*time.Second {
			return errors.New("unreleased report failed before the hold deadline")
		}
		return nil
	default:
		return nil
	}
	original, _ := state.Get(variable)
	url, _ := state.Get(location)
	if id == "" || original != id || url != "/reports/"+id {
		return errors.New("lost original report ID or Location")
	}
	c.observations = append(c.observations, fmt.Sprintf("%d %s", len(httpclient.History(ctx)), step))
	if err := c.check(ctx, bucket, c.prefix, id, code); err != nil {
		return err
	}
	return c.attempts(ctx, id, attempts)
}
