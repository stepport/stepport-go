//go:build acceptance

package s3_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/stepport/stepport-go"
)

type writeFault struct {
	mode, outcome      string
	previous, retained int
}

func TestS3Faults(t *testing.T) {
	f := newFixture(t, 6)
	// Keep the same relative key in both projects throughout the fault
	// sequence. The last hex digit distinguishes their expected contents.
	const shared = "shared"
	own := strings.TrimSuffix(f.prefix, "/")
	sample := expectedReport(shared, int(own[len(own)-1]-'0'))
	prefix := f.controlCopy(t, "isolation", shared, sample)
	if !t.Run("isolation", func(t *testing.T) {
		peerEndpoint, peerPrefix := os.Getenv("PEER_S3_ENDPOINT"), os.Getenv("PEER_S3_PREFIX")
		common := own[:len(own)-1]
		neighbors := f.prefix == common+"0/" && peerPrefix == common+"1/" || f.prefix == common+"1/" && peerPrefix == common+"0/"
		if !neighbors || localAddress(t, peerEndpoint) == localAddress(t, f.endpoint) || peerEndpoint == os.Getenv("APP_URL") {
			t.Fatal("expected two distinct projects with neighboring prefixes")
		}
		// Try both an out-of-scope key and our own credentials on the
		// neighboring service. The other project's secrets are never needed.
		peer := fixture{endpoint: peerEndpoint}
		for _, client := range []*awss3.Client{f.probe, peer.client(t, "reader", nil)} {
			if _, err := independentGet(t.Context(), client, bucket, key(peerPrefix+"controls/isolation/", shared), nil, "AccessDenied"); err != nil {
				t.Fatal(err)
			}
		}
		f.counts(t, 0, 1)
	}) {
		return
	}

	for _, fault := range []writeFault{
		{mode: "deny", outcome: "denied", previous: 0, retained: 0},
		{mode: "collision", outcome: "conflict", previous: 2, retained: 1},
		{mode: "lost-ack", outcome: "lost-ack", previous: 4, retained: 1},
	} {
		if !t.Run(fault.mode, func(t *testing.T) {
			c := reportCase{fixture: f, name: fault.mode, fault: &fault, bucket: bucket, prefix: f.prefix}
			c.run(t, "", "")
			if fault.retained == 1 {
				// A FAILED job with an object must not satisfy absence.
				negative := reportCase{fixture: f, name: "failed-present", id: c.id, bucket: bucket, prefix: f.prefix}
				negative.run(t, absent, "s3.absent: S3 object present")
				// Compare the three-payment descriptor against the failed ID.
				// A collision has the right size and a different report ID.
				want := ""
				if fault.mode == "collision" {
					want = "s3.match: S3 metadata mismatch"
				}
				comparison := reportCase{fixture: f, name: "failed-match", id: c.id, bucket: bucket, prefix: f.prefix}
				comparison.run(t, matchNext, want)
			}
			tries := fault.previous + 2
			// Count the isolation copy, recovery report and any object
			// remaining at the failed job's key. Extra output must fail.
			f.counts(t, tries, 2+fault.retained)
			for _, id := range []string{c.id, c.nextID} {
				if f.reports[id] != nil {
					f.remove(t, f.prefix, id)
					f.reports[id] = nil
				}
			}
			f.verifyReports(t)
			f.counts(t, tries, 1)
			if _, err := independentGet(t.Context(), f.probe, bucket, key(prefix, shared), sample, ""); err != nil {
				t.Fatal(err)
			}
		}) {
			return
		}
	}
}

// These private scenarios use the registered HTTP and S3 steps. Only the
// test hook has setup credentials and can select the local writer fault.
func (fault writeFault) feature() string {
	payments, observation := "", present
	if fault.previous == 0 {
		payments = `
    When I send an HTTP request to "POST /payments" using "authorize.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    When I send an HTTP request to "POST /payments" using "decline.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "DECLINED"
    When I send an HTTP request to "POST /payments" using "third-payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "AUTHORIZED"`
	}
	if fault.mode == "deny" {
		observation = absent
	}
	return fmt.Sprintf(`Feature: Report publication controls
  Scenario: Reconcile the failed job and verify independent recovery%s
    When I name the next HTTP request "submission"
    And I send an HTTP request to "POST /reports?mode=hold"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "reportId"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    And the HTTP response body should match "pending.json"
    And the S3 object "report" should be absent
    When I send an HTTP request to "GET /reports/${reportId}"
    Then the HTTP response status should be 200
    And the HTTP response body should match "pending.json"
    When I send an HTTP request to "PUT /reports/${reportId}"
    Then the HTTP response status should be 204
    When I select the HTTP response for "submission"
    And I poll the HTTP Location until "$.status" changes from "PENDING" to "FAILED" within "3s"
    Then the HTTP response status should be 200
    And the HTTP response body should match "failed.json"
    And %s
    When I send an HTTP request to "POST /reports"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "nextId"
    And the HTTP response header "Location" should equal "/reports/${nextId}"
    And the HTTP response field "$.status" should equal "PENDING"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response status should be 200
    And the HTTP response body should match "three-payments.json"
    And the S3 object "next" should match "three.json"
    When I send an HTTP request to "GET /reports/${reportId}"
    Then the HTTP response status should be 200
    And the HTTP response body should match "failed.json"
    And %s
`, payments, observation, observation)
}

func (c *reportCase) afterFault(ctx context.Context, step string) error {
	state, _ := stepport.FromContext(ctx)
	switch step {
	case `I save the HTTP response field "$.id" as "reportId"`:
		return c.saveID(state, "reportId", &c.id)
	case `I save the HTTP response field "$.id" as "nextId"`:
		if err := c.saveID(state, "nextId", &c.nextID); err != nil {
			return err
		}
		c.reports[c.nextID] = expectedReport(c.nextID, 3)
	case matchNext:
		if err := c.check(ctx, bucket, c.prefix, c.nextID, ""); err != nil {
			return err
		}
		return c.attempts(ctx, c.nextID, 1)
	case absent, present:
		if len(c.reads.requests) == 1 {
			return c.prepareFault(ctx)
		}
		if err := c.evidence(ctx, c.id, publication{1, c.fault.outcome}); err != nil {
			return err
		}
		code := ""
		if c.fault.mode == "deny" {
			code = "NoSuchKey"
		}
		if err := c.check(ctx, bucket, c.prefix, c.id, code); err != nil {
			return err
		}
		if c.nextID == "" {
			// Before recovery, allow only the isolation control and any
			// original bytes retained at the failed job's key.
			h, err := c.inventory(ctx, 1+c.fault.retained)
			if err != nil || !writerAttempts(h, c.fault.previous+1) {
				return errors.New("unexpected publication before recovery")
			}
		}
	}
	return nil
}

func (c *reportCase) prepareFault(ctx context.Context) error {
	if err := c.check(ctx, bucket, c.prefix, c.id, "NoSuchKey"); err != nil {
		return err
	}
	if err := c.attempts(ctx, c.id, 0); err != nil {
		return err
	}
	if err := c.arm(ctx); err != nil {
		return err
	}
	if err := c.evidence(ctx, c.id, publication{0, "armed"}); err != nil {
		return err
	}
	code := "NoSuchKey"
	switch c.fault.mode {
	case "collision":
		// Compare the entire original sentinel before and after release.
		c.reports[c.id] = expectedReport(sentinelID, 3)
		code = ""
	case "lost-ack":
		// The stored bytes describe a completed report despite HTTP FAILED.
		c.reports[c.id] = expectedReport(c.id, 3)
	}
	return c.check(ctx, bucket, c.prefix, c.id, code)
}

func (c *reportCase) arm(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	out, err := c.setup.PutObject(ctx, &awss3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(sentinel),
		Body: strings.NewReader(""), IfMatch: aws.String("*"),
	}, func(o *awss3.Options) {
		o.APIOptions = append(o.APIOptions,
			smithyhttp.SetHeaderValue("X-Fixture-Report-Key", key(c.prefix, c.id)),
			smithyhttp.SetHeaderValue("X-Fixture-Report-Fault", c.fault.mode))
	})
	if err != nil || out == nil || headers(out.ResultMetadata, 200) == nil || ctx.Err() != nil {
		return errors.New("cannot arm S3 publication control")
	}
	return nil
}

func (c *reportCase) faultHistory(got []string) error {
	want := []string{"POST 202", "GET 200", "PUT 204", "GET 200", "POST 202", "GET 200", "GET 200"}
	if c.fault.previous == 0 {
		want = append([]string{"POST 201", "POST 201", "POST 201"}, want...)
	}
	report := "GET /" + bucket + "/" + key(c.prefix, c.id)
	next := "GET /" + bucket + "/" + key(c.prefix, c.nextID)
	if !slices.Equal(got, want) || !slices.Equal(c.reads.requests, []string{report, report, next, report}) {
		return errors.New("unexpected failed report or recovery sequence")
	}
	return nil
}
