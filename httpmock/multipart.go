package httpmock

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"strconv"

	"github.com/stepport/stepport-go"
)

func (a recordedAttempt) checkParts(sc *stepport.Scenario, file string) error {
	parts, err := a.multipartParts()
	if err != nil {
		return err
	}
	if err := sc.MatchFixture(file, parts); err != nil {
		return errors.New("recorded multipart metadata did not match the fixture")
	}
	return nil
}

// Parse the provider's byte capture, never a text rendering or the
// provider's parsed form. Do not decode transfer encodings or open paths.
func (a recordedAttempt) multipartParts() ([]any, error) {
	if !a.requestBytesKnown {
		return nil, errors.New("captured request body bytes unavailable")
	}
	req := a.request
	kind, params, err := mime.ParseMediaType(req.Headers.Get("Content-Type"))
	boundary := params["boundary"]
	if err != nil || kind != "multipart/form-data" || len(req.Headers.Values("Content-Type")) != 1 || multipart.NewWriter(io.Discard).SetBoundary(boundary) != nil {
		return nil, errors.New("expected a single multipart/form-data header with a boundary")
	}
	if len(req.Body) > 1<<20 {
		return nil, errors.New("captured multipart form exceeds 1 MiB")
	}
	reader := multipart.NewReader(bytes.NewReader(req.Body), boundary)
	var parts []any
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF && len(parts) > 0 {
			return parts, nil
		}
		if err != nil || len(parts) >= 32 {
			return nil, errors.New("expected a complete multipart form with 1 to 32 parts")
		}
		h := part.Header
		disposition, fields, err := mime.ParseMediaType(h.Get("Content-Disposition"))
		if err != nil || len(h.Values("Content-Disposition")) != 1 || disposition != "form-data" || fields["name"] == "" {
			return nil, fmt.Errorf("invalid disposition for multipart part %d", len(parts)+1)
		}
		h.Del("Content-Disposition")
		headers := map[string]any{}
		for key, values := range h {
			list := make([]any, len(values))
			for i, v := range values {
				list[i] = v
			}
			headers[key] = list
		}
		digest := sha256.New()
		size, err := io.Copy(digest, part)
		if err != nil {
			return nil, fmt.Errorf("incomplete multipart part %d", len(parts)+1)
		}
		meta := map[string]any{
			"name": fields["name"], "headers": headers,
			"size":   json.Number(strconv.FormatInt(size, 10)),
			"sha256": hex.EncodeToString(digest.Sum(nil)),
		}
		if filename, ok := fields["filename"]; ok {
			meta["filename"] = filename
		}
		parts = append(parts, meta)
	}
}
