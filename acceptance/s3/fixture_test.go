//go:build acceptance

package s3_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsmiddleware "github.com/aws/aws-sdk-go-v2/aws/middleware"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	"github.com/aws/smithy-go/logging"
	"github.com/aws/smithy-go/middleware"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

const (
	deadline = 500 * time.Millisecond
	sentinel = "protected/sentinel"
	// A collision copy has the expected length and payment count. Its
	// report ID must still fail the metadata comparison.
	sentinelID = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
)

type fixture struct {
	endpoint, prefix         string
	probe, setup, cleanup    *awss3.Client
	reports                  map[string]*reportObject // nil when the exact key should be absent
	expectedAttempts         int
	readerAttempts, injected int
	attemptsByID             map[string]publication
}

type publication struct {
	attempts int
	outcome  string
}

func localAddress(t *testing.T, endpoint string) string {
	t.Helper()
	addr, err := netip.ParseAddrPort(strings.TrimPrefix(endpoint, "http://"))
	if err != nil || addr.Addr() != netip.MustParseAddr("127.0.0.1") || addr.Port() == 0 || endpoint != "http://"+addr.String() {
		t.Fatal("expected an explicit loopback port")
	}
	return addr.String()
}

func newFixture(t *testing.T, expectedAttempts int) *fixture {
	t.Helper()
	f := &fixture{
		endpoint:         os.Getenv("S3_ENDPOINT"),
		prefix:           os.Getenv("S3_PREFIX"),
		reports:          make(map[string]*reportObject),
		expectedAttempts: expectedAttempts,
		attemptsByID:     make(map[string]publication),
	}
	if localAddress(t, f.endpoint) == localAddress(t, os.Getenv("APP_URL")) ||
		!regexp.MustCompile("^runs/[0-9a-f]{32}/$").MatchString(f.prefix) {
		t.Fatal("expected separate endpoints and a disposable S3 prefix")
	}
	seen := make(map[string]bool)
	secret := regexp.MustCompile("^[0-9a-f]{64}$")
	for _, name := range []string{"PLAYGROUND_TOKEN", "S3_READER_SECRET", "S3_SETUP_SECRET", "S3_CLEANUP_SECRET"} {
		value := os.Getenv(name)
		if !secret.MatchString(value) || seen[value] {
			t.Fatal("expected distinct disposable credentials")
		}
		seen[value] = true
	}
	f.probe = f.client(t, "reader", nil)
	f.setup = f.client(t, "setup", nil)
	f.cleanup = f.client(t, "cleanup", nil)

	// Verify the actual bucket and scoped missing-key permission before
	// enabling ConfirmMissing. Only setup can see the protected sentinel.
	if err := f.check(t.Context(), bucket, f.prefix, "preflight", "NoSuchKey"); err != nil {
		t.Fatal(err)
	}
	f.seed(t, sentinel, expectedReport(sentinelID, 3))
	f.counts(t, 0, 0)
	t.Cleanup(func() { f.removeReports(t) })
	return f
}

// Each role has explicit credentials and its own transport. Never fall back
// to AWS configuration, an HTTP proxy or another destination.
func (f *fixture) client(t *testing.T, role string, audit *reads) *awss3.Client {
	address := localAddress(t, f.endpoint)
	secret := os.Getenv("S3_" + strings.ToUpper(role) + "_SECRET")
	h := &http.Client{
		Timeout:       deadline,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if addr != address {
					return nil, errors.New("unexpected S3 destination")
				}
				return (&net.Dialer{}).DialContext(ctx, network, address)
			},
		},
	}
	if audit != nil {
		audit.RoundTripper, h.Transport = h.Transport, audit
	}
	return awss3.New(awss3.Options{
		BaseEndpoint: aws.String(f.endpoint), Region: "us-east-1", UsePathStyle: true,
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: "report-" + role, SecretAccessKey: secret}, nil
		}),
		HTTPClient: h, Retryer: aws.NopRetryer{}, Logger: logging.Nop{},
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
}

func headers(meta middleware.Metadata, status int) http.Header {
	r, ok := awsmiddleware.GetRawResponse(meta).(*smithyhttp.Response)
	if !ok || r == nil || r.Response == nil || r.StatusCode != status {
		return nil
	}
	return r.Header
}

type reportObject struct {
	body, contentType string
	metadata          map[string]string
}

// The original 202 and the known payment inputs determine the exact bytes.
// Neither the HTTP poll nor the object supplies the expected count.
func expectedReport(id string, count int) *reportObject {
	return &reportObject{
		body:        `{"id":"` + id + `","status":"COMPLETED","count":` + strconv.Itoa(count) + `}`,
		contentType: "application/json",
		metadata:    map[string]string{"report-version": "1", "report-id": id},
	}
}

func (f *fixture) seed(t *testing.T, path string, sample *reportObject) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), deadline)
	defer cancel()
	out, err := f.setup.PutObject(ctx, &awss3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(path), IfNoneMatch: aws.String("*"),
		Body: strings.NewReader(sample.body), ContentType: aws.String(sample.contentType), Metadata: sample.metadata,
	})
	if err != nil || out == nil || headers(out.ResultMetadata, 200) == nil {
		t.Fatal("cannot seed S3 fixture")
	}
}

func key(prefix, id string) string { return prefix + "reports/" + id + ".json" }

func (f *fixture) check(ctx context.Context, name, prefix, id, code string) error {
	_, err := independentGet(ctx, f.probe, name, key(prefix, id), f.reports[id], code)
	return err
}

// Use a separate signed SDK call. Never send raw SDK errors, headers, object
// keys or payloads to the test runner.
func independentGet(parent context.Context, client *awss3.Client, name, path string, want *reportObject, code string, options ...func(*awss3.Options)) (http.Header, error) {
	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	out, err := client.GetObject(ctx, &awss3.GetObjectInput{Bucket: aws.String(name), Key: aws.String(path)}, options...)
	if err != nil {
		if out != nil && out.Body != nil {
			_ = out.Body.Close()
		}
		var response *smithyhttp.ResponseError
		var api smithy.APIError
		status := map[string]int{"NoSuchKey": 404, "NoSuchBucket": 404, "AccessDenied": 403}[code]
		if out == nil && ctx.Err() == nil && status != 0 && errors.As(err, &response) && response.HTTPStatusCode() == status &&
			errors.As(err, &api) && api.ErrorCode() == code {
			return nil, nil
		}
		return nil, errors.New("unexpected independent S3 failure")
	}
	if out == nil || out.Body == nil {
		return nil, errors.New("incomplete independent S3 response")
	}
	body, err := io.ReadAll(io.LimitReader(out.Body, (64<<10)+1))
	closeErr := out.Body.Close()
	h := headers(out.ResultMetadata, 200)
	// The Playground v1 contract asks for the digest and exact bytes
	// from the same full response. ETag is opaque.
	if err != nil || closeErr != nil || ctx.Err() != nil || h == nil || code != "" || want == nil ||
		out.ContentRange != nil || aws.ToInt32(out.MissingMeta) != 0 ||
		string(body) != want.body || sha256.Sum256(body) != sha256.Sum256([]byte(want.body)) ||
		aws.ToInt64(out.ContentLength) != int64(len(want.body)) || aws.ToString(out.ContentType) != want.contentType ||
		len(h.Values("Content-Type")) != 1 || !maps.Equal(out.Metadata, want.metadata) {
		return nil, errors.New("unexpected S3 object, bytes or metadata")
	}
	for name := range want.metadata {
		if len(h.Values("X-Amz-Meta-"+name)) != 1 {
			return nil, errors.New("missing or ambiguous S3 metadata")
		}
	}
	return h, nil
}

// An unchanged object cannot prove that the writer made only one PUT.
// Only the setup identity can query the local fixture's signed sentinel.
func (f *fixture) attempts(ctx context.Context, id string, want int) error {
	return f.evidence(ctx, id, publication{attempts: want})
}

func (f *fixture) evidence(ctx context.Context, id string, want publication) error {
	if err := f.checkAttempts(ctx, id, want); err != nil {
		return err
	}
	f.attemptsByID[id] = want
	return nil
}

func (f *fixture) checkAttempts(ctx context.Context, id string, want publication) error {
	h, err := independentGet(ctx, f.setup, bucket, sentinel, expectedReport(sentinelID, 3), "", func(o *awss3.Options) {
		o.APIOptions = append(o.APIOptions, smithyhttp.SetHeaderValue("X-Fixture-Report-Id", id))
	})
	values := h.Values("X-Fixture-Report-Attempts")
	var outcomes []string
	if want.outcome != "" {
		outcomes = []string{want.outcome}
	}
	if err != nil || len(values) != 1 || values[0] != strconv.Itoa(want.attempts) ||
		!slices.Equal(h.Values("X-Fixture-Report-Outcome"), outcomes) {
		return errors.New("unexpected per-key S3 publication evidence")
	}
	return nil
}

var errUnexpectedObjects = errors.New("unexpected scoped S3 object count")

func (f *fixture) inventory(ctx context.Context, objects int) (http.Header, error) {
	h, err := independentGet(ctx, f.setup, bucket, sentinel, expectedReport(sentinelID, 3), "")
	owned := h.Values("X-Fixture-Objects")
	if err != nil || len(owned) != 1 {
		return nil, errors.New("missing or ambiguous S3 inventory evidence")
	}
	if owned[0] != strconv.Itoa(objects) {
		return nil, errUnexpectedObjects
	}
	return h, nil
}

func writerAttempts(h http.Header, want int) bool {
	return slices.Equal(h.Values("X-Fixture-Writer-Attempts"), []string{strconv.Itoa(want)})
}

func (f *fixture) counts(t *testing.T, attempts, objects int) {
	t.Helper()
	ctx := context.WithoutCancel(t.Context())
	h, err := f.inventory(ctx, objects)
	if err != nil {
		t.Fatal(err)
	}
	// Cleanup also runs after early failures, before all submissions may have run.
	if t.Failed() {
		return
	}
	if !writerAttempts(h, attempts) {
		t.Fatalf("expected %d publication attempts", attempts)
	}
	// The fixture retains attempt history after deletion. Recheck the last
	// expected count for every tracked key before and after cleanup.
	for id, want := range f.attemptsByID {
		if err := f.checkAttempts(ctx, id, want); err != nil {
			t.Error(err)
		}
	}
}

func (f *fixture) remove(t *testing.T, prefix, id string) {
	t.Helper()
	if err := f.deleteAndVerify(context.WithoutCancel(t.Context()), prefix, id); err != nil {
		t.Error(err)
	}
}

func (f *fixture) deleteAndVerify(parent context.Context, prefix, id string) error {
	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	out, err := f.cleanup.DeleteObject(ctx, &awss3.DeleteObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key(prefix, id)),
	})
	if err != nil || out == nil || headers(out.ResultMetadata, 204) == nil || f.check(parent, bucket, prefix, id, "NoSuchKey") != nil {
		return errors.New("cannot verify scoped report cleanup")
	}
	return nil
}

func (f *fixture) removeReports(t *testing.T) {
	// Own only the exact keys reserved by our submissions. A failed
	// scenario can still leave an object, including an unexpected P101 write.
	for id, expected := range f.reports {
		if expected == nil && !t.Failed() {
			continue
		}
		f.remove(t, f.prefix, id)
	}
	f.counts(t, f.expectedAttempts, 0)
	if !t.Failed() {
		if _, err := fmt.Fprintf(t.Output(), "S3 attempts GET=%d injected=%d PUT=%d\n",
			f.readerAttempts, f.injected, f.expectedAttempts); err != nil {
			t.Error("could not report S3 attempt counts")
		}
	}
}
