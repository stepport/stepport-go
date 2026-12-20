package httpcontract

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/stepport/stepport-go/internal/fixture"
)

func TestSchemaCases(t *testing.T) {
	var tests struct {
		Schemas object
		Cases   []struct {
			Schema      object
			Data, Error string
		}
	}
	data, err := os.ReadFile("../../spec/http-contracts.json")
	if err != nil || json.Unmarshal(data, &tests) != nil || len(tests.Cases) == 0 {
		t.Fatal("invalid portable cases")
	}
	for i, tc := range tests.Cases {
		c := compiler{definitions: tests.Schemas, remaining: 4096, active: map[string]bool{}}
		value, err := fixture.Decode([]byte(tc.Data))
		if err != nil {
			t.Fatal("invalid case input")
		}
		s, err := c.compile(tc.Schema, 0)
		if err == nil {
			err = s.check(value, "$")
		}
		if (err == nil) != (tc.Error == "") || err != nil && (!strings.Contains(err.Error(), tc.Error) || strings.Contains(err.Error(), "private-")) {
			t.Errorf("case %d: wanted %q, got %v", i, tc.Error, err)
		}
	}
}

const contractRoot = "../../acceptance/fixtures/contracts"

func exampleResponse() Response {
	return Response{Method: "GET", Address: "https://example.test/payments/123?key=private-url", Status: 200,
		Header: http.Header{"Content-Type": {"application/json; charset=utf-8"}, "Etag": {"private-etag"}, "Cache-Control": {"private, no-cache"}, "Vary": {"Accept"}},
		Body:   []byte(`{"id":"123","customerId":"c","amount":20,"currency":"BRL","status":"AUTHORIZED"}`)}
}

func TestServiceExamples(t *testing.T) {
	var tests []struct {
		OperationID, MediaType string
		Status                 int
		Body                   json.RawMessage
		Valid                  bool
	}
	data, err := os.ReadFile(contractRoot + "/examples.json")
	if err != nil || json.Unmarshal(data, &tests) != nil || len(tests) < 6 {
		t.Fatal("missing service examples")
	}
	for i, tc := range tests {
		response := exampleResponse()
		response.Header.Set("Content-Type", tc.MediaType)
		response.Status, response.Body = tc.Status, tc.Body
		err := Check(contractRoot, "payments.json", tc.OperationID, response)
		if (err == nil) != tc.Valid {
			t.Errorf("service example %d: %v", i, err)
		}
	}
}

func TestSelectedResponse(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		change     func(*Response)
	}{
		{"full", "", func(*Response) {}},
		{"method", "method or path", func(r *Response) { r.Method = "PATCH" }},
		{"path", "method or path", func(r *Response) { r.Address = "https://example.test/payments/a/b" }},
		{"status", "status 201", func(r *Response) { r.Status = 201 }},
		{"unsupported media", "media type", func(r *Response) { r.Header.Set("Content-Type", "text/html") }},
		{"ambiguous media", "media type", func(r *Response) { r.Header.Add("Content-Type", "application/json") }},
		{"header missing", "expected one", func(r *Response) { r.Header.Del("etag") }},
		{"header ambiguous", "expected one", func(r *Response) { r.Header.Add("ETag", "another") }},
		{"header drift", "outside enum", func(r *Response) { r.Header.Set("Cache-Control", "private-policy") }},
		{"duplicate key", "invalid JSON", func(r *Response) { r.Body = []byte(`{"id":1,"id":2}`) }},
		{"wrong schema", "unexpected field", func(r *Response) { r.Header.Set("Content-Type", "application/vnd.stepport.summary+json") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := exampleResponse()
			tc.change(&r)
			err := Check(contractRoot, "payments.json", "getPayment", r)
			if (err == nil) != (tc.want == "") || err != nil && (!strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "getPayment") || strings.Contains(err.Error(), "private-")) {
				t.Fatal("unexpected or unsafe contract diagnostic")
			}
		})
	}
	for _, file := range []string{"../contracts/payments.json", "missing.json", "https://example.test/contract"} {
		if Check(contractRoot, file, "getPayment", exampleResponse()) == nil {
			t.Fatal("expected local file rejection")
		}
	}
}

func TestSchemaBudgets(t *testing.T) {
	for _, depth := range []int{5, 65} {
		var node object = object{"type": "string"}
		for range depth {
			node = object{"type": "array", "items": node}
		}
		c := compiler{remaining: 4096}
		if depth == 5 {
			c.remaining = 5
		}
		if _, err := c.compile(node, 0); err == nil || !strings.Contains(err.Error(), "limit") {
			t.Fatal("unbounded schema")
		}
	}
}
