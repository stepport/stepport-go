package inventory_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

// The baseline uses the same application, reader and CSV without StepPort.
func (tr *trial) runDirect(t *testing.T, want string) {
	t.Helper()
	expected, err := os.ReadFile("fixtures/stock.csv")
	if err != nil || len(expected) != 22 {
		t.Fatal("invalid inventory CSV expectation")
	}
	tr.request(t, http.MethodPost, "/exports", http.StatusAccepted)
	batch, err := tr.waitStock(expected)
	if want != "" {
		if err == nil || err.Error() != want || (want == "context canceled") != (tr.ctx.Err() == context.Canceled) {
			t.Fatalf("expected direct client to report %s", want)
		}
		return
	}
	if err != nil {
		t.Fatal("direct inventory verification failed")
	}
	raw := tr.request(t, http.MethodGet, "/batches/"+batch, http.StatusOK)
	var result map[string]int
	if json.Unmarshal(raw, &result) != nil || len(result) != 1 || result["items"] != 2 {
		t.Fatal("unexpected batch contents")
	}
}

func (tr *trial) request(t *testing.T, method, path string, status int) []byte {
	t.Helper()
	req, err := http.NewRequestWithContext(tr.ctx, method, tr.url+path, nil)
	if err != nil {
		t.Fatal("invalid inventory request")
	}
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal("inventory request failed")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1025))
	if resp.Body.Close() != nil || err != nil || resp.StatusCode != status || len(data) > 1024 {
		t.Fatal("unexpected inventory response")
	}
	return data
}

// Only an authorized NoSuchKey permits another attempt. One successful
// response supplies everything, including the ID for the public lookup.
func (tr *trial) waitStock(expected []byte) (string, error) {
	ctx, cancel := context.WithTimeout(tr.ctx, 3*time.Second)
	defer cancel()
	for attempt := 1; attempt <= 8; attempt++ {
		batch, err := tr.readStock(ctx, expected)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil || batch != "" {
			return batch, err
		}
		if attempt < 8 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	return "", errors.New("inventory absent")
}

func (tr *trial) readStock(parent context.Context, expected []byte) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 500*time.Millisecond)
	defer cancel()
	out, err := tr.reader.GetObject(ctx, &awss3.GetObjectInput{
		Bucket: aws.String("inventory-exports"), Key: aws.String(tr.prefix + "snapshots/north.csv"),
	})
	if err != nil {
		var response *smithyhttp.ResponseError
		var api smithy.APIError
		if errors.As(err, &response) && errors.As(err, &api) {
			if response.HTTPStatusCode() == 404 && api.ErrorCode() == "NoSuchKey" {
				return "", nil
			}
			if response.HTTPStatusCode() == 403 && api.ErrorCode() == "AccessDenied" {
				return "", errors.New("access denied")
			}
		}
		return "", errors.New("unconfirmed inventory read")
	}
	body, err := io.ReadAll(io.LimitReader(out.Body, 1025))
	if out.Body.Close() != nil || err != nil || ctx.Err() != nil || out.ContentRange != nil ||
		aws.ToInt64(out.ContentLength) != int64(len(body)) || len(body) != len(expected) ||
		aws.ToString(out.ContentType) != "text/csv" {
		return "", errors.New("invalid CSV response")
	}
	if sha256.Sum256(body) != sha256.Sum256(expected) || !bytes.Equal(body, expected) {
		return "", errors.New("CSV mismatch")
	}
	batch := out.Metadata["batch"]
	if batch != "lot-42" {
		return "", errors.New("batch mismatch")
	}
	return batch, nil
}
