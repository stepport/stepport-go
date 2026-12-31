//go:build acceptance

package s3_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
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
)

type fixture struct {
	endpoint, prefix      string
	probe, setup, cleanup *awss3.Client
	ids                   map[string]bool
}

func localAddress(t *testing.T, endpoint string) string {
	t.Helper()
	addr, err := netip.ParseAddrPort(strings.TrimPrefix(endpoint, "http://"))
	if err != nil || addr.Addr() != netip.MustParseAddr("127.0.0.1") || addr.Port() == 0 || endpoint != "http://"+addr.String() {
		t.Fatal("expected an explicit loopback port")
	}
	return addr.String()
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{endpoint: os.Getenv("S3_ENDPOINT"), prefix: os.Getenv("S3_PREFIX"), ids: make(map[string]bool)}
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
	ctx, cancel := context.WithTimeout(t.Context(), deadline)
	defer cancel()
	out, err := f.setup.PutObject(ctx, &awss3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(sentinel), IfNoneMatch: aws.String("*"),
		Body: strings.NewReader(expectedBody("guard")), ContentType: aws.String("application/json"),
		Metadata: map[string]string{"report-version": "1", "report-id": "guard"},
	})
	if err != nil || headers(out.ResultMetadata, 200) == nil {
		t.Fatal("cannot seed protected sentinel")
	}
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

// The stack starts without payments. Derive the exact expected payload
// from this known input and the original 202, independently of the result.
func expectedBody(id string) string {
	return `{"id":"` + id + `","status":"COMPLETED","count":0}`
}

func key(prefix, id string) string { return prefix + "reports/" + id + ".json" }

func (f *fixture) check(ctx context.Context, name, prefix, id, code string) error {
	_, err := independentGet(ctx, f.probe, name, key(prefix, id), id, code)
	return err
}

// Use a separate signed SDK call. Never send raw SDK errors, headers, object
// keys or payloads to the test runner.
func independentGet(parent context.Context, client *awss3.Client, name, path, id, code string) (http.Header, error) {
	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	out, err := client.GetObject(ctx, &awss3.GetObjectInput{Bucket: aws.String(name), Key: aws.String(path)})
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
	want := expectedBody(id)
	h := headers(out.ResultMetadata, 200)
	// The Playground v1 contract asks for the digest and exact bytes
	// from the same full response. ETag is opaque.
	if err != nil || closeErr != nil || ctx.Err() != nil || h == nil || code != "" ||
		out.ContentRange != nil || aws.ToInt32(out.MissingMeta) != 0 ||
		string(body) != want || sha256.Sum256(body) != sha256.Sum256([]byte(want)) ||
		aws.ToInt64(out.ContentLength) != int64(len(want)) || aws.ToString(out.ContentType) != "application/json" ||
		len(h.Values("Content-Type")) != 1 || len(h.Values("X-Amz-Meta-Report-Id")) != 1 || len(h.Values("X-Amz-Meta-Report-Version")) != 1 ||
		len(out.Metadata) != 2 || out.Metadata["report-version"] != "1" || out.Metadata["report-id"] != id {
		return nil, errors.New("unexpected S3 object, bytes or metadata")
	}
	return h, nil
}

// These counters are local fixture evidence only. Seeing a single object
// cannot establish the number of conditional publication attempts.
func (f *fixture) counts(t *testing.T, attempts, objects int) {
	t.Helper()
	h, err := independentGet(context.WithoutCancel(t.Context()), f.setup, bucket, sentinel, "guard", "")
	if err != nil || h.Get("X-Fixture-Writer-Attempts") != strconv.Itoa(attempts) ||
		h.Get("X-Fixture-Objects") != strconv.Itoa(objects) {
		t.Fatalf("expected an intact sentinel, %d writes and %d scoped objects", attempts, objects)
	}
}

func (f *fixture) removeReports(t *testing.T) {
	parent := context.WithoutCancel(t.Context())
	// Own only the exact keys reserved by our submissions. A failed
	// scenario can still leave an object, including an unexpected P101 write.
	for id, expectPublication := range f.ids {
		if !expectPublication && !t.Failed() {
			continue
		}
		ctx, cancel := context.WithTimeout(parent, deadline)
		out, err := f.cleanup.DeleteObject(ctx, &awss3.DeleteObjectInput{
			Bucket: aws.String(bucket), Key: aws.String(key(f.prefix, id)),
		})
		cancel()
		if err != nil || headers(out.ResultMetadata, 204) == nil || f.check(parent, bucket, f.prefix, id, "NoSuchKey") != nil {
			t.Error("cannot verify scoped report cleanup")
		}
	}
	f.counts(t, 2, 0)
}
