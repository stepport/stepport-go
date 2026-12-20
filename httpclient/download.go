package httpclient

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

func (c client) registerDownloads(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpclient.download", Pattern: "I download {string} within {int} decoded bytes",
		Usage:   "Read a GET response incrementally and limit the decoded bytes.",
		Example: `I download "GET /test/binary/receipt" within 2097152 decoded bytes`,
	}, c.download)
	r.Step(stepport.Step{
		ID: "httpclient.downloadBounded", Pattern: "I download {string} within {int} encoded and {int} decoded bytes",
		Usage:   "Read a GET response with separate limits for visible encoded and decoded bytes.",
		Example: `I download "GET /test/binary/receipt" within 65536 encoded and 2097152 decoded bytes`,
	}, c.download)
	r.Step(stepport.Step{
		ID: "httpclient.downloadStatus", Pattern: "the HTTP download status should be {int}",
		Usage:   "Check the status of the latest completed download.",
		Example: `the HTTP download status should be 200`,
	}, checkDownloadStatus)
	r.Step(stepport.Step{
		ID: "httpclient.downloadHeader", Pattern: "the HTTP download header {string} should equal {string}",
		Usage:   "Compare a single header of the latest completed download.",
		Example: `the HTTP download header "Content-Type" should equal "application/octet-stream"`,
	}, checkDownloadHeader)
	r.Step(stepport.Step{
		ID: "httpclient.downloadSaveHeader", Pattern: "I save the HTTP download header {string} as {string}",
		Usage:   "Save the only value of a header from the latest completed download in scenario state.",
		Example: `I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"`,
	}, saveDownloadHeader)
	r.Step(stepport.Step{
		ID: "httpclient.downloadSize", Pattern: "the HTTP download {string} size should be {int} bytes",
		Usage:   "Compare the encoded or decoded size of the latest completed download.",
		Example: `the HTTP download "decoded" size should be 2097152 bytes`,
	}, checkDownloadSize)
	r.Step(stepport.Step{
		ID: "httpclient.downloadDigest", Pattern: "the HTTP download {string} SHA-256 should equal {string}",
		Usage:   "Compare the encoded or decoded SHA-256 digest with a hexadecimal string.",
		Example: `the HTTP download "decoded" SHA-256 should equal "91d3beb88a9b2f778a6c44a1c53b63d3c79931845a9aef84b3fb414610bd1938"`,
	}, checkDownloadDigest)
	r.Step(stepport.Step{
		ID: "httpclient.downloadUnavailable", Pattern: "the HTTP download encoded measurements should be unavailable",
		Usage:   "Require a transport-decoded response without encoded size or digest.",
		Example: `the HTTP download encoded measurements should be unavailable`,
	}, checkDownloadUnavailable)
}

// Downloads have their own scenario slot. A digest must never masquerade as
// a buffered empty body, or replace the selected response in named history.
type download struct {
	status  int
	header  http.Header
	encoded *downloadStats
	decoded downloadStats
}

type downloadStats struct {
	size   int64
	digest string
}

const maxDownloadBytes = 64 << 20

func downloadLimit(raw string) (int64, error) {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 || n > maxDownloadBytes {
		return 0, fmt.Errorf("expected a download byte count between 0 and %d", maxDownloadBytes)
	}
	return n, nil
}

func (c client) download(ctx context.Context, args stepport.Arguments) error {
	s := ctx.Value(stateKey{}).(*state)
	options, name := s.pending, s.requestName
	s.pending, s.requestName, s.last, s.attempt, s.download = requestOptions{}, "", response{}, nil, nil
	if name != "" {
		return errors.New("HTTP request names apply only to buffered sends")
	}
	if args.Table != nil || args.DocString != nil {
		return errors.New("unexpected argument for HTTP download")
	}

	decoded, err := downloadLimit(args.Values[len(args.Values)-1])
	if err != nil {
		return err
	}
	var encoded *int64
	if len(args.Values) == 3 {
		n, err := downloadLimit(args.Values[1])
		if err != nil {
			return err
		}
		encoded = &n
	}

	res, stop, err := c.startStream(ctx, args.Values[0], options)
	if err != nil {
		return err
	}
	defer stop()
	d, err := readDownload(res, encoded, decoded)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	s.download = d
	return nil
}

// Count only bytes read from the transport. When Go transparently removes
// gzip, even the original Content-Length is gone. Never substitute decoded
// bytes for encoded evidence or silently skip a caller's encoded limit.
func readDownload(res *http.Response, encodedLimit *int64, decodedLimit int64) (*download, error) {
	d := &download{status: res.StatusCode, header: res.Header}
	if res.Uncompressed {
		if encodedLimit != nil {
			return nil, diagnostic.Mark(diagnostic.Unavailable, errors.New("HTTP download encoded limit unavailable after automatic decompression"))
		}
		if err := d.readDecoded(res.Body, decodedLimit); err != nil {
			return nil, err
		}
		return d, nil
	}

	limit := int64(maxDownloadBytes)
	if encodedLimit != nil {
		limit = *encodedLimit
	}
	// A single extra byte distinguishes exact EOF from an overrun, even
	// when gzip prefetches from a chunked response with no declared size.
	body := &io.LimitedReader{R: res.Body, N: limit + 1}
	sum := sha256.New()
	src := io.TeeReader(body, sum)
	codings := res.Header.Values("Content-Encoding")
	var err error
	switch {
	case len(codings) == 0 || (len(codings) == 1 && strings.EqualFold(codings[0], "identity")):
		err = d.readDecoded(src, decodedLimit)
	case len(codings) == 1 && strings.EqualFold(codings[0], "gzip"):
		var z *gzip.Reader
		z, err = gzip.NewReader(src)
		if err == nil {
			defer func() { _ = z.Close() }()
			err = d.readDecoded(z, decodedLimit)
		} else {
			err = transportError("HTTP download", "read gzip header", err)
		}
	default:
		return nil, errors.New("HTTP download requires identity or gzip content encoding")
	}
	if body.N == 0 {
		return nil, fmt.Errorf("HTTP download exceeds %d encoded bytes", limit)
	}
	if err != nil {
		return nil, err
	}
	d.encoded = &downloadStats{size: limit + 1 - body.N, digest: hex.EncodeToString(sum.Sum(nil))}
	return d, nil
}

func (d *download) readDecoded(src io.Reader, limit int64) error {
	sum := sha256.New()
	n, err := io.Copy(sum, io.LimitReader(src, limit+1))
	if n > limit {
		return fmt.Errorf("HTTP download exceeds %d decoded bytes", limit)
	}
	if err != nil {
		return transportError("HTTP download", "read decoded body", err)
	}
	d.decoded = downloadStats{size: n, digest: hex.EncodeToString(sum.Sum(nil))}
	return nil
}

func lastDownload(ctx context.Context, args stepport.Arguments) (*download, error) {
	if args.Table != nil || args.DocString != nil {
		return nil, errors.New("unexpected argument for HTTP download check")
	}
	d := ctx.Value(stateKey{}).(*state).download
	if d == nil {
		return nil, diagnostic.Mark(diagnostic.Selection, errors.New("no completed HTTP download in this scenario"))
	}
	return d, nil
}

func checkDownloadStatus(ctx context.Context, args stepport.Arguments) error {
	d, err := lastDownload(ctx, args)
	if err != nil {
		return err
	}
	want, err := strconv.Atoi(args.Values[0])
	if err != nil || want < 100 || want > 599 {
		return errors.New("expected an HTTP download status between 100 and 599")
	}
	if d.status != want {
		return diagnostic.Compare(fmt.Errorf("expected HTTP download status %d, got %d", want, d.status), "status", "exactly", int64(want), int64(d.status))
	}
	return nil
}

func downloadHeaderValues(ctx context.Context, args stepport.Arguments) ([]string, error) {
	d, err := lastDownload(ctx, args)
	if err != nil {
		return nil, err
	}
	key := args.Values[0]
	if !httpconfig.Token(key) {
		return nil, errors.New("invalid HTTP download header name")
	}
	return d.header.Values(key), nil
}

func checkDownloadHeader(ctx context.Context, args stepport.Arguments) error {
	values, err := downloadHeaderValues(ctx, args)
	if err != nil {
		return err
	}
	return checkHeaderValue(ctx, args, "download header", values)
}

func saveDownloadHeader(ctx context.Context, args stepport.Arguments) error {
	values, err := downloadHeaderValues(ctx, args)
	if err != nil {
		return err
	}
	if len(values) != 1 {
		return diagnostic.Mark(diagnostic.Selection, fmt.Errorf("expected one HTTP download header value, got %d", len(values)))
	}
	sc, _ := stepport.FromContext(ctx)
	return sc.Set(args.Values[1], values[0])
}

func downloadMeasurement(ctx context.Context, args stepport.Arguments) (*downloadStats, error) {
	d, err := lastDownload(ctx, args)
	if err != nil {
		return nil, err
	}
	switch args.Values[0] {
	case "decoded":
		return &d.decoded, nil
	case "encoded":
		if d.encoded == nil {
			return nil, diagnostic.Mark(diagnostic.Unavailable, errors.New("HTTP download encoded measurements unavailable after automatic decompression"))
		}
		return d.encoded, nil
	default:
		return nil, errors.New("expected encoded or decoded HTTP download measurements")
	}
}

func checkDownloadSize(ctx context.Context, args stepport.Arguments) error {
	got, err := downloadMeasurement(ctx, args)
	if err != nil {
		return err
	}
	want, err := downloadLimit(args.Values[1])
	if err != nil {
		return err
	}
	if got.size != want {
		return diagnostic.Compare(fmt.Errorf("expected HTTP download of %d %s bytes, got %d", want, args.Values[0], got.size), "bytes", "exactly", want, got.size)
	}
	return nil
}

func checkDownloadDigest(ctx context.Context, args stepport.Arguments) error {
	got, err := downloadMeasurement(ctx, args)
	if err != nil {
		return err
	}
	sc, _ := stepport.FromContext(ctx)
	want, err := sc.Interpolate(args.Values[1])
	if err != nil {
		return err
	}
	if len(want) != sha256.Size*2 {
		return errors.New("expected a 64-digit hexadecimal SHA-256 digest")
	}
	if _, err := hex.DecodeString(want); err != nil {
		return errors.New("expected a 64-digit hexadecimal SHA-256 digest")
	}
	if !strings.EqualFold(got.digest, want) {
		return fmt.Errorf("HTTP download %s SHA-256 mismatch", args.Values[0])
	}
	return nil
}

func checkDownloadUnavailable(ctx context.Context, args stepport.Arguments) error {
	d, err := lastDownload(ctx, args)
	if err != nil {
		return err
	}
	if d.encoded != nil {
		return errors.New("HTTP download encoded measurements are available")
	}
	return nil
}
