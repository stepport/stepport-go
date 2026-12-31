package s3reader

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsmiddleware "github.com/aws/aws-sdk-go-v2/aws/middleware"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	"github.com/aws/smithy-go/logging"
	"github.com/aws/smithy-go/tracing"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

const (
	maxBody     = 64 << 10
	maxMetadata = 2 << 10
	readBudget  = 500 * time.Millisecond
)

// Reader is the only capability needed from a suite-owned S3 client.
// The suite supplies an explicit endpoint, scoped credentials and an HTTP
// client, disables signing logs and owns transport cleanup. Implementations
// must honor cancellation and never retry or follow redirects.
type Reader interface {
	GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error)
}

type object struct {
	Body        []byte
	ContentType string
	Metadata    map[string]string
}

func validReader(r Reader) bool {
	v := reflect.ValueOf(r)
	switch v.Kind() {
	case reflect.Invalid:
		return false
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		if v.IsNil() {
			return false
		}
	}
	if client, ok := r.(*s3.Client); ok {
		cfg := client.Options()
		h, ok := cfg.HTTPClient.(*http.Client)
		return ok && h != nil && cfg.Region != "" && cfg.BaseEndpoint != nil && *cfg.BaseEndpoint != "" &&
			cfg.Credentials != nil && !cfg.ClientLogMode.IsSigning()
	}
	return true
}

func singleGet(o *s3.Options) {
	o.Retryer, o.RetryMaxAttempts = aws.NopRetryer{}, 1
	o.Logger, o.ClientLogMode = logging.Nop{}, 0
	o.TracerProvider = tracing.NopTracerProvider{}
	o.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
	// Do not mutate the suite's shared client. Cap even the error bodies
	// that the SDK buffers for XML decoding or drains on malformed replies.
	client, _ := o.HTTPClient.(*http.Client)
	o.HTTPClient = smithyhttp.ClientDoFunc(func(req *http.Request) (*http.Response, error) {
		if client == nil {
			return nil, errors.New("expected an HTTP client")
		}
		local := *client
		local.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		resp, err := local.Do(req)
		if err == nil {
			resp.Body = http.MaxBytesReader(nil, resp.Body, maxBody)
			if resp.StatusCode == http.StatusNotFound {
				// The SDK flattens duplicate XML codes. Check the original bounded
				// reply first, then require the SDK to agree on the error below.
				data, readErr := io.ReadAll(resp.Body)
				closeErr := resp.Body.Close()
				if readErr != nil || closeErr != nil || !missingReply(resp.Header, data) {
					return nil, errors.New("unconfirmed S3 absence")
				}
				resp.Body = io.NopCloser(bytes.NewReader(data))
			}
		}
		return resp, err
	})
}

func missingReply(header http.Header, data []byte) bool {
	if codes := header.Values("X-Amz-Error-Code"); len(codes) > 1 || len(codes) == 1 && codes[0] != "NoSuchKey" {
		return false
	}
	var reply struct {
		XMLName xml.Name `xml:"Error"`
		Codes   []struct {
			Value string `xml:",innerxml"`
		} `xml:"Code"`
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	if d.Decode(&reply) != nil || len(reply.Codes) != 1 || reply.Codes[0].Value != "NoSuchKey" {
		return false
	}
	return len(bytes.TrimSpace(data[d.InputOffset():])) == 0
}

// A second failure in the chain prevents any conclusion about absence.
func confirmedMissing(err error) bool {
	for cause := err; cause != nil; cause = errors.Unwrap(cause) {
		if _, joined := cause.(interface{ Unwrap() []error }); joined {
			return false
		}
	}
	var response *smithyhttp.ResponseError
	var api smithy.APIError
	return errors.As(err, &response) && response.Response != nil &&
		response.Response.Response != nil && response.HTTPStatusCode() == http.StatusNotFound &&
		errors.As(response.Err, &api) && api.ErrorCode() == "NoSuchKey"
}

// Only a verified NoSuchKey is (false, nil). All other failures discard
// partial evidence and return a fixed diagnostic without the SDK error chain.
func read(parent context.Context, reader Reader, bucket, key string, verifiedMissing bool, maxBytes int) (result object, present bool, err error) {
	// Keep errors and panics from suite implementations out of Godog reports.
	defer func() {
		if recover() != nil {
			result, present, err = object{}, false, errors.New("indeterminate S3 read")
		}
	}()
	if !validReader(reader) || maxBytes <= 0 || maxBytes > maxBody {
		return object{}, false, errors.New("invalid S3 reader or byte limit")
	}
	ctx, cancel := context.WithTimeout(parent, readBudget)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return object{}, false, err
	}
	result, present, err = get(ctx, reader, &s3.GetObjectInput{Bucket: &bucket, Key: &key}, verifiedMissing, maxBytes)
	if ctx.Err() != nil {
		return object{}, false, ctx.Err()
	}
	deadline, _ := ctx.Deadline()
	if !time.Now().Before(deadline) {
		return object{}, false, context.DeadlineExceeded
	}
	if err != nil {
		return object{}, false, errors.New("indeterminate S3 read")
	}
	return result, present, nil
}

func get(ctx context.Context, reader Reader, in *s3.GetObjectInput, verifiedMissing bool, maxBytes int) (result object, present bool, err error) {
	out, err := reader.GetObject(ctx, in, singleGet)
	if out != nil && out.Body != nil {
		defer func() {
			if closeErr := out.Body.Close(); closeErr != nil {
				err = closeErr
			}
		}()
	}
	if err != nil {
		if out == nil && verifiedMissing && confirmedMissing(err) {
			return object{}, false, nil
		}
		return object{}, false, err
	}
	result, err = consume(out, maxBytes)
	return result, err == nil, err
}

func consume(out *s3.GetObjectOutput, limit int) (object, error) {
	incomplete := errors.New("incomplete S3 object")
	if out == nil || out.Body == nil || out.ContentRange != nil || aws.ToInt32(out.MissingMeta) != 0 ||
		aws.ToInt64(out.ContentLength) > int64(limit) {
		return object{}, incomplete
	}
	// A ranged response may deserialize successfully even though it only
	// contains part of the object.
	if raw := awsmiddleware.GetRawResponse(out.ResultMetadata); raw != nil {
		resp, ok := raw.(*smithyhttp.Response)
		if !ok || resp == nil || resp.Response == nil || resp.StatusCode != http.StatusOK {
			return object{}, incomplete
		}
		if len(resp.Header.Values("Content-Type")) > 1 {
			return object{}, incomplete
		}
		// The SDK can collapse repeated metadata into a single map value.
		// Reject ambiguous headers before comparing values or byte counts.
		for name, values := range resp.Header {
			field, metadata := strings.CutPrefix(strings.ToLower(name), "x-amz-meta-")
			if metadata && (field == "" || len(values) != 1) {
				return object{}, incomplete
			}
		}
	}
	meta := make(map[string]string)
	size := 0
	for name, value := range out.Metadata {
		size += len(name) + len(value)
		lower := strings.ToLower(name)
		if _, exists := meta[lower]; exists || name == "" || size > maxMetadata {
			return object{}, incomplete
		}
		meta[lower] = value
	}
	body, err := io.ReadAll(io.LimitReader(out.Body, int64(limit)+1))
	if err != nil || len(body) > limit || out.ContentLength != nil && *out.ContentLength != int64(len(body)) {
		return object{}, incomplete
	}
	return object{Body: body, ContentType: aws.ToString(out.ContentType), Metadata: meta}, nil
}
