package httpclient

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/stepport/stepport-go"
)

func TestMetadataCases(t *testing.T) {
	var cases struct {
		Cookies []string
		Cases   []struct {
			Name, Key string
			Value     *string
		}
		Invalid [][]string
		Headers []struct {
			Values  []string
			Count   int
			Capture *string
		}
	}
	data, err := os.ReadFile("../spec/http-metadata.json")
	if err != nil || json.Unmarshal(data, &cases) != nil || len(cases.Cases) == 0 || len(cases.Headers) == 0 {
		t.Fatal("invalid metadata examples")
	}
	for i, tc := range cases.Cases {
		value, err := attribute(cases.Cookies, tc.Name, tc.Key)
		if (err == nil) != (tc.Value != nil) || err == nil && value != *tc.Value {
			t.Errorf("cookie case %d: unexpected outcome", i)
		}
	}
	for _, fields := range cases.Invalid {
		key := "Secure"
		if strings.Contains(fields[0], "Expires") {
			key = "Expires"
		}
		if _, err := attribute(fields, "locale", key); err == nil || strings.Contains(err.Error(), "private") {
			t.Error("expected safe rejection of malformed or ambiguous cookie")
		}
	}
	for _, tc := range cases.Headers {
		s := &state{last: response{status: 200, header: http.Header{"X-Test": tc.Values}}}
		ctx := context.WithValue(t.Context(), stateKey{}, s)
		args := stepport.Arguments{Values: []string{"x-TEST", strconv.Itoa(tc.Count)}}
		if err := headerCount(ctx, args); err != nil {
			t.Fatal(err)
		}
		value, err := oneHeader(ctx, args)
		if (err == nil) != (tc.Capture != nil) || err == nil && value != *tc.Capture {
			t.Error("missing, empty or multiple field values confused")
		}
	}
}
