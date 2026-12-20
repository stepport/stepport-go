package httpclient

import (
	"encoding/json"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
)

// Each case must agree across a one-byte reader, a coalesced read, and a
// reader returning the last bytes together with EOF.
func TestStreamCorpus(t *testing.T) {
	var cases []struct {
		Name, Format, Input, Error string
		Bytes, RecordBytes         int
		Records                    []struct {
			ID, Kind string
			Value    any
		}
	}
	data, err := os.ReadFile("../spec/http-streams.json")
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.UseNumber()
	d.DisallowUnknownFields()
	if err := d.Decode(&cases); err != nil || len(cases) == 0 {
		t.Fatalf("invalid stream cases: %v", err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			if tc.Bytes == 0 {
				tc.Bytes = 4096
			}
			if tc.RecordBytes == 0 {
				tc.RecordBytes = 1024
			}
			limits := streamLimits{format: tc.Format, bytes: tc.Bytes, recordBytes: tc.RecordBytes}
			for _, input := range []io.Reader{
				strings.NewReader(tc.Input),
				iotest.OneByteReader(strings.NewReader(tc.Input)),
				iotest.DataErrReader(strings.NewReader(tc.Input)),
			} {
				r := newRecordReader(input, limits)
				for i, want := range tc.Records {
					got, err := r.next()
					if err != nil || got.id != want.ID || got.kind != want.Kind || !reflect.DeepEqual(got.value, want.Value) {
						t.Fatalf("incorrect record %d: %v", i+1, err)
					}
				}
				_, err := r.next()
				if tc.Error == "" && err != io.EOF || tc.Error != "" && (err == nil || err.Error() != tc.Error) {
					t.Errorf("expected EOF or %q, got %v", tc.Error, err)
				}
			}
		})
	}
}

func TestStreamInvalidEncoding(t *testing.T) {
	r := newRecordReader(strings.NewReader("\"\xff\"\n"), streamLimits{format: "ndjson", bytes: 12, recordBytes: 10})
	if _, err := r.next(); err == nil || err.Error() != "invalid UTF-8" {
		t.Fatalf("invalid encoding accepted: %v", err)
	}
}

func TestStreamBackpressure(t *testing.T) {
	// A tiny first record may cause a bounded buffer fill, but must never
	// drain the following records before another read is requested.
	input := strings.NewReader(strings.Repeat("{}\n", 10000))
	r := newRecordReader(input, streamLimits{format: "ndjson", bytes: 30000, recordBytes: 100})
	if _, err := r.next(); err != nil || input.Len() < 30000-4096 {
		t.Errorf("unexpected read-ahead, remaining=%d: %v", input.Len(), err)
	}
}
