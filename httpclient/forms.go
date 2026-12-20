package httpclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/fixture"
	"github.com/stepport/stepport-go/internal/httpconfig"
)

func (c client) registerForms(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpclient.multipart", Pattern: "I send a multipart form to {string}",
		Usage:   "Stream ordered parts from a name, type, value, file table. Use a literal fixture path for a file.",
		Example: `I send a multipart form to "POST /payments/${paymentId}/attachments"`,
	}, func(ctx context.Context, args stepport.Arguments) error { return c.execute(ctx, args, multipartForm) })
	r.Step(stepport.Step{
		ID: "httpclient.form", Pattern: "I send a URL-encoded form to {string}",
		Usage:   "Encode a name and value table with repeated keys.",
		Example: `I send a URL-encoded form to "POST ${env.BANK_URL}/form/${customerId}"`,
	}, func(ctx context.Context, args stepport.Arguments) error { return c.execute(ctx, args, urlForm) })
}

const maxFormBytes = 1 << 20

type formPayload struct {
	body      io.Reader
	mediaType string
	files     []*os.File
}

func (p *formPayload) close() {
	for _, f := range p.files {
		_ = f.Close()
	}
}

func (c client) formBody(ctx context.Context, args stepport.Arguments, mode sendMode) (*formPayload, error) {
	if args.Table == nil || args.DocString != nil || len(args.Table.Rows) < 2 || len(args.Table.Rows) > 33 || args.Table.Rows[0] == nil {
		return nil, errors.New("expected a form table with 1 to 32 data rows")
	}
	if mode == urlForm {
		values := url.Values{}
		size := 0
		err := optionRows(ctx, args, func(name, val string) error {
			if len(name)+len(val) > maxFormBytes-size {
				return errors.New("form exceeds 1 MiB")
			}
			size += len(name) + len(val)
			values.Add(name, val)
			return nil
		})
		if err != nil {
			return nil, err
		}
		data := values.Encode()
		if len(data) > maxFormBytes {
			return nil, errors.New("encoded form exceeds 1 MiB")
		}
		return &formPayload{body: strings.NewReader(data), mediaType: "application/x-www-form-urlencoded"}, nil
	}

	sc, _ := stepport.FromContext(ctx)
	payload := new(formPayload)
	if err := payload.multipart(sc, c.fixtures, args); err != nil {
		payload.close()
		return nil, err
	}
	return payload, nil
}

// Buffer only MIME framing. The transport pulls each file on demand, with
// no pipe, background writer, temporary file or replayable GetBody.
func (p *formPayload) multipart(sc *stepport.Scenario, root string, args stepport.Arguments) error {
	var readers []io.Reader
	var frame strings.Builder
	writer := multipart.NewWriter(&frame)
	p.mediaType = writer.FormDataContentType()
	remaining := int64(maxFormBytes)
	for i, row := range args.Table.Rows {
		columns := [4]string{"name", "type", "value", "file"}
		if row == nil || len(row.Cells) != len(columns) {
			return errors.New("expected multipart columns name, type, value, file")
		}
		for j, cell := range row.Cells {
			if cell == nil || (i == 0 && cell.Value != columns[j]) {
				return errors.New("expected multipart columns name, type, value, file")
			}
			columns[j] = cell.Value
		}
		if i == 0 {
			continue
		}
		name, kind, value, file := columns[0], columns[1], columns[2], columns[3]
		base, sub, ok := strings.Cut(kind, "/")
		if !ok || !httpconfig.Token(base) || !httpconfig.Token(sub) || !httpconfig.Token(name) || len(name)+len(kind) > 512 {
			return fmt.Errorf("multipart part %d: invalid field name or media type", i)
		}
		fields := map[string]string{"name": name}
		var source io.Reader
		var size int64
		if file != "" {
			if value != "" || strings.Contains(file, "${") || !httpconfig.Token(path.Base(file)) || len(file) > 1024 {
				return fmt.Errorf("multipart part %d: expected a literal file path with a simple filename and an empty value", i)
			}
			f, err := fixture.Open(root, file)
			if err != nil {
				return fmt.Errorf("multipart part %d: cannot open fixture", i)
			}
			p.files = append(p.files, f)
			info, err := f.Stat()
			if err != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("multipart part %d: invalid fixture", i)
			}
			size = info.Size()
			fields["filename"] = path.Base(file)
			source = &filePart{R: f, N: size}
		} else {
			text, err := sc.Interpolate(value)
			if err != nil {
				return fmt.Errorf("multipart part %d: invalid text value", i)
			}
			source, size = strings.NewReader(text), int64(len(text))
		}
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", mime.FormatMediaType("form-data", fields))
		h.Set("Content-Type", kind)
		if _, err := writer.CreatePart(h); err != nil {
			return errors.New("cannot encode multipart header")
		}
		remaining -= int64(frame.Len())
		if size > remaining {
			return errors.New("multipart form exceeds 1 MiB")
		}
		remaining -= size
		readers = append(readers, strings.NewReader(frame.String()), source)
		frame.Reset()
	}
	if err := writer.Close(); err != nil || int64(frame.Len()) > remaining {
		return errors.New("cannot finish multipart form within 1 MiB")
	}
	p.body = io.MultiReader(append(readers, strings.NewReader(frame.String()))...)
	return nil
}

// Limit growth to the size checked at open and fail on a shortened fixture.
type filePart io.LimitedReader

func (p *filePart) Read(b []byte) (int, error) {
	n, err := (*io.LimitedReader)(p).Read(b)
	if err == io.EOF && p.N > 0 {
		return n, io.ErrUnexpectedEOF
	}
	return n, err
}
