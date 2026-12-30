package s3reader

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	"github.com/aws/smithy-go/logging"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

func sdkOptions(endpoint string, logs io.Writer) s3.Options {
	return s3.Options{
		BaseEndpoint: aws.String(endpoint), Region: "us-east-1", UsePathStyle: true,
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: "private-id", SecretAccessKey: "private-secret", SessionToken: "private-token"}, nil
		}),
		HTTPClient:    &http.Client{Transport: &http.Transport{DisableKeepAlives: true}},
		Logger:        logging.NewStandardLogger(logs),
		ClientLogMode: aws.LogRequestWithBody | aws.LogResponseWithBody | aws.LogRetries,
	}
}

func TestSDKReader(t *testing.T) {
	const key = "runs/Case/a b+é#?%2F/private"
	const absent = "<Error><Code>NoSuchKey</Code><Message>private</Message></Error>"
	for _, tc := range []struct {
		name                       string
		status                     int
		wire                       string
		verified, present, missing bool
	}{
		{"present", 200, "private-body", false, true, false},
		{"empty", 200, "", true, true, false},
		{"repeated metadata", 200, "private", true, false, false},
		{"conflicting content type", 200, "private", true, false, false},
		{"partial", 206, "private", true, false, false},
		{"unexpected status", 204, "", true, false, false},
		{"missing", 404, absent, true, false, true},
		{"duplicate codes", 404, "<Error><Code>NoSuchBucket</Code><Code>NoSuchKey</Code></Error>", true, false, false},
		{"extra document", 404, absent + "<Error><Code>AccessDenied</Code></Error>", true, false, false},
		{"conflicting header", 404, absent, true, false, false},
		{"unverified", 404, absent, false, false, false},
		{"wrong bucket", 404, "<Error><Code>NoSuchBucket</Code></Error>", true, false, false},
		{"ambiguous", 404, "", true, false, false},
		{"denied", 403, "<Error><Code>AccessDenied</Code></Error>", true, false, false},
		{"expired", 403, "<Error><Code>ExpiredToken</Code></Error>", true, false, false},
		{"wrong status", 403, absent, true, false, false},
		{"oversized error", 404, absent + strings.Repeat(" ", maxBody), true, false, false},
		{"throttled", 503, "<Error><Code>SlowDown</Code></Error>", true, false, false},
		{"redirect", 307, "", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "GET" || r.URL.Path != "/reports/"+key || r.Header.Get("Authorization") == "" ||
					r.Header.Get("X-Amz-Security-Token") != "private-token" || r.Header.Get("Range") != "" {
					t.Error("expected signed GET on the exact key")
				}
				if tc.status == 307 {
					w.Header().Set("Location", "/other?private")
				}
				w.Header().Set("Content-Type", "application/json")
				if tc.name == "conflicting content type" {
					w.Header().Add("Content-Type", "text/plain")
				}
				if tc.name == "conflicting header" {
					w.Header().Set("X-Amz-Error-Code", "AccessDenied")
				}
				w.Header().Set("X-Amz-Meta-Report-ID", "Case")
				if tc.name == "repeated metadata" {
					w.Header().Add("X-Amz-Meta-Report-ID", "private")
				}
				w.WriteHeader(tc.status)
				if tc.wire != "" {
					_, _ = io.WriteString(w, tc.wire)
				}
			}))
			defer server.Close()
			var logs bytes.Buffer
			reader := s3.New(sdkOptions(server.URL, &logs))
			obj, present, err := read(t.Context(), reader, "reports", key, tc.verified, maxBody)
			if (err == nil) != (tc.present || tc.missing) || present != tc.present || calls.Load() != 1 {
				t.Fatalf("present %t, failed %t, requests %d", present, err != nil, calls.Load())
			}
			if logs.Len() != 0 || err != nil && (strings.Contains(err.Error(), "private") || errors.Unwrap(err) != nil) {
				t.Fatal("reader exposed diagnostics")
			}
			if present && (string(obj.Body) != tc.wire || obj.ContentType != "application/json" || obj.Metadata["report-id"] != "Case") {
				t.Fatal("unexpected object")
			}
		})
	}
}

func TestSDKReaderConfig(t *testing.T) {
	var nilClient *s3.Client
	if validReader(nil) || validReader(nilClient) {
		t.Fatal("missing reader")
	}
	for _, change := range []func(*s3.Options){
		func(o *s3.Options) { o.BaseEndpoint = nil },
		func(o *s3.Options) { o.Region = "" },
		func(o *s3.Options) { o.HTTPClient = nil },
		func(o *s3.Options) { o.Credentials = nil },
		func(o *s3.Options) { o.ClientLogMode = aws.LogSigning },
	} {
		cfg := sdkOptions("http://127.0.0.1:1234", io.Discard)
		change(&cfg)
		if validReader(s3.New(cfg)) {
			t.Fatal("unsafe or incomplete configuration accepted")
		}
	}
}

func TestJoinedFailureCannotConfirmAbsence(t *testing.T) {
	missing := &smithyhttp.ResponseError{
		Response: &smithyhttp.Response{Response: &http.Response{StatusCode: http.StatusNotFound}},
		Err:      &smithy.GenericAPIError{Code: "NoSuchKey"},
	}
	for _, failure := range []error{
		errors.Join(context.DeadlineExceeded, missing),
		errors.Join(missing, errors.New("private")),
	} {
		f := readerCall(func(context.Context) (*s3.GetObjectOutput, error) { return nil, failure })
		_, present, err := read(t.Context(), f, "reports", "private", true, maxBody)
		if err == nil || present || strings.Contains(err.Error(), "private") {
			t.Fatal("mixed evidence must remain indeterminate")
		}
	}
}

type readerCall func(context.Context) (*s3.GetObjectOutput, error)

func (f readerCall) GetObject(ctx context.Context, _ *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	return f(ctx)
}

type trackedBody struct {
	io.Reader
	closed   int
	closeErr error
}

func (b *trackedBody) Close() error {
	b.closed++
	return b.closeErr
}

type brokenStream struct{}

func (brokenStream) Read([]byte) (int, error) { panic("private") }

func TestReaderClosesIncompleteStreams(t *testing.T) {
	private := errors.New("private")
	for _, change := range []func(*s3.GetObjectOutput, *trackedBody) error{
		func(_ *s3.GetObjectOutput, _ *trackedBody) error { return private },
		func(_ *s3.GetObjectOutput, b *trackedBody) error { b.closeErr = private; return nil },
		func(_ *s3.GetObjectOutput, b *trackedBody) error { b.Reader = brokenStream{}; return nil },
		func(o *s3.GetObjectOutput, _ *trackedBody) error { o.ContentLength = aws.Int64(7); return nil },
		func(o *s3.GetObjectOutput, _ *trackedBody) error {
			o.ContentLength = aws.Int64(maxBody + 1)
			return nil
		},
		func(o *s3.GetObjectOutput, _ *trackedBody) error {
			o.ContentRange = aws.String("bytes 0-3/9")
			return nil
		},
		func(o *s3.GetObjectOutput, _ *trackedBody) error {
			o.Metadata = map[string]string{"x": strings.Repeat("y", maxMetadata)}
			return nil
		},
		func(o *s3.GetObjectOutput, _ *trackedBody) error {
			o.Metadata = map[string]string{"A": "v", "a": "w"}
			return nil
		},
		func(o *s3.GetObjectOutput, _ *trackedBody) error { o.MissingMeta = aws.Int32(1); return nil },
	} {
		body := &trackedBody{Reader: strings.NewReader("test")}
		out := &s3.GetObjectOutput{Body: body}
		f := readerCall(func(context.Context) (*s3.GetObjectOutput, error) { return out, change(out, body) })
		obj, present, err := read(t.Context(), f, "reports", "private", true, maxBody)
		if err == nil || strings.Contains(err.Error(), "private") || errors.Is(err, private) || present ||
			obj.Body != nil || obj.Metadata != nil || body.closed != 1 {
			t.Fatal("incomplete object or unsafe diagnostics")
		}
	}
}

func TestReaderLimits(t *testing.T) {
	for _, size := range []int{maxBody, maxBody + 10} {
		source := strings.NewReader(strings.Repeat("a", size))
		body := &trackedBody{Reader: source}
		f := readerCall(func(context.Context) (*s3.GetObjectOutput, error) {
			return &s3.GetObjectOutput{Body: body, Metadata: map[string]string{"A": strings.Repeat("b", maxMetadata-1)}}, nil
		})
		obj, present, err := read(t.Context(), f, "reports", "private", true, maxBody)
		if (err == nil) != (size == maxBody) || present != (size == maxBody) || source.Len() != max(size-maxBody-1, 0) || body.closed != 1 {
			t.Fatal("expected bounded reads without Content-Length")
		}
		if present && (len(obj.Body) != maxBody || len(obj.Metadata["a"]) != maxMetadata-1) {
			t.Fatal("short object")
		}
	}
}

func TestReaderCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, budget := range []time.Duration{readBudget * 2, 100 * time.Millisecond, 0} {
			ctx, cancel := context.WithTimeout(t.Context(), budget)
			at := time.Now()
			calls := 0
			reader := readerCall(func(ctx context.Context) (*s3.GetObjectOutput, error) {
				calls++
				<-ctx.Done()
				return &s3.GetObjectOutput{Body: http.NoBody}, nil
			})
			_, ok, err := read(ctx, reader, "reports", "private", true, maxBody)
			cancel()
			if ok || !errors.Is(err, context.DeadlineExceeded) || time.Since(at) != min(budget, readBudget) || calls > 1 || budget == 0 && calls != 0 {
				t.Fatal("read ignored the caller deadline or accepted a late result")
			}
		}
	})
}

type failingTransport struct{ calls int }

func (f *failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	f.calls++
	return nil, errors.New("transport failed: private")
}

func TestSDKTransportFailure(t *testing.T) {
	var logs bytes.Buffer
	transport := new(failingTransport)
	cfg := sdkOptions("http://127.0.0.1:1234", &logs)
	cfg.HTTPClient = &http.Client{Transport: transport}
	_, present, err := read(t.Context(), s3.New(cfg), "reports", "private", true, maxBody)
	if err == nil || strings.Contains(err.Error(), "private") || logs.Len() != 0 || present || transport.calls != 1 {
		t.Fatal("expected one failed request with safe diagnostics")
	}
}

func TestCancellationDuringTransfer(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reader, writer := io.Pipe()
	body := &trackedBody{Reader: reader}
	stream := readerCall(func(context.Context) (*s3.GetObjectOutput, error) {
		go func() {
			_, _ = io.WriteString(writer, "private")
			cancel()
			_ = writer.Close()
		}()
		return &s3.GetObjectOutput{Body: body}, nil
	})
	obj, present, err := read(ctx, stream, "reports", "private", true, maxBody)
	if !errors.Is(err, context.Canceled) || present || obj.Body != nil || body.closed != 1 {
		t.Fatal("expected cancellation to discard the response and close the body")
	}
}
