package httpmock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWireSequence(t *testing.T) {
	var mu sync.Mutex
	var ids, deleted []string
	var scenario string
	const routePattern = `{
  "method":"POST","urlPath":"/a%2Fb",
  "headers":{"X-Trace":{"equalTo":"abc"}},
  "cookies":{"c":{"equalTo":"1"}},
  "queryParameters":{"p":{"equalTo":"v"}},
  "bodyPatterns":[{"equalToJson":"{\"a\":1}"}]
 }`
	var wantRoute map[string]any
	if err := json.Unmarshal([]byte(routePattern), &wantRoute); err != nil {
		t.Fatal(err)
	}
	// Entries are installed in reverse order so the sequence stays inactive until ready.
	expected := []struct{ from, to, reply string }{
		{"2", "", `{"fault":"CONNECTION_RESET_BY_PEER"}`},
		{"1", "2", `{"fault":"EMPTY_RESPONSE","fixedDelayMilliseconds":17}`},
		{"Started", "1", `{"status":200,"body":"ok","headers":{"Set-Cookie":["a=1","b=2"]}}`},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "POST" && r.URL.Path == "/base/__admin/mappings":
			var m struct {
				ID, ScenarioName, RequiredScenarioState, NewScenarioState string
				Request, Response                                         map[string]any
			}
			if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			i := len(ids)
			if i == 0 {
				scenario = m.ScenarioName
			}
			if i >= len(expected) || !eventID.MatchString(scenario) || m.ScenarioName != scenario ||
				!eventID.MatchString(m.ID) || slices.Contains(ids, m.ID) {
				t.Errorf("unexpected mapping: %+v", m)
				w.WriteHeader(400)
				return
			}
			ids = append(ids, m.ID)
			want := expected[i]
			var response map[string]any
			if err := json.Unmarshal([]byte(want.reply), &response); err != nil {
				t.Error(err)
			}
			if !reflect.DeepEqual(m.Request, wantRoute) || !reflect.DeepEqual(m.Response, response) ||
				m.RequiredScenarioState != want.from || m.NewScenarioState != want.to {
				t.Errorf("unexpected sequence entry %d: %+v", i, m)
			}
			w.WriteHeader(http.StatusCreated)
		case r.Method == "GET" && r.URL.Path == "/base/__admin/requests":
			id := r.URL.Query().Get("matchingStub")
			index := slices.Index(ids, id)
			if index < 0 {
				t.Errorf("unknown journal filter %q", id)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writeAdminResponse(t, w, fmt.Sprintf(`{"requests":[{"id":"00000000-0000-4000-8000-00000000000%d",
   "stubMapping":{"id":%q},
   "request":{"method":"POST","url":"/a%%2Fb?p=v&p=z+a",
    "headers":{"cookie":"c=1","x-trace":["abc","d"]},
    "bodyAsBase64":"eyJhIjoxfQ==","body":"ignored"}
   }],"meta":{"total":1}}`, index, id))
		case r.Method == "DELETE":
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/base/__admin/"))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	pattern := route{
		Method: "POST", Path: "/a%2Fb",
		Headers: map[string]string{"X-Trace": "abc"}, Cookies: map[string]string{"c": "1"},
		Query: map[string]string{"p": "v"}, JSON: map[string]any{"a": 1},
	}
	ok := "ok"
	stub, err := wiremock(srv.URL+"/base/").enable(t.Context(), pattern, []reply{
		{Status: 200, Body: &ok, Headers: http.Header{"Set-Cookie": {"a=1", "b=2"}}},
		{Fault: "emptyResponse", Delay: 17 * time.Millisecond},
		{Fault: "connectionReset"},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls, err := stub.calls(t.Context())
	if err != nil || len(calls) != 3 {
		t.Fatalf("calls %#v, error %v", calls, err)
	}
	for _, c := range calls {
		if c.Method != "POST" || c.Path != "/a%2Fb" || !slices.Equal(c.Query["p"], []string{"v", "z a"}) ||
			!slices.Equal(c.Headers.Values("X-Trace"), []string{"abc", "d"}) ||
			c.Headers.Get("Cookie") != "c=1" || string(c.Body) != `{"a":1}` {
			t.Fatalf("unexpected recorded request: %+v", c)
		}
	}
	if err := stub.remove(t.Context()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(ids) != 3 || !slices.Equal(deleted, []string{
		"mappings/" + ids[2], "mappings/" + ids[1], "mappings/" + ids[0],
		"requests/00000000-0000-4000-8000-000000000000",
		"requests/00000000-0000-4000-8000-000000000001",
		"requests/00000000-0000-4000-8000-000000000002",
	}) {
		t.Fatalf("created %v, deleted %v", ids, deleted)
	}
}

func TestWireSequenceRollsBackAcceptedMappings(t *testing.T) {
	var mu sync.Mutex
	var first string
	var deleted bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method + " " + r.URL.RequestURI() {
		case "POST /__admin/mappings":
			if first != "" {
				http.Error(w, "SECRET", http.StatusConflict)
				return
			}
			var m struct{ ID string }
			if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
				t.Error(err)
			}
			first = m.ID
		case "DELETE /__admin/mappings/" + first:
			deleted = true
		case "GET /__admin/requests?matchingStub=" + first:
			writeAdminResponse(t, w, `{"requests":[]}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	_, err := wiremock(srv.URL).enable(t.Context(), route{Method: "GET", Path: "/a"}, []reply{{Status: 503}, {Status: 200}})
	mu.Lock()
	defer mu.Unlock()
	if err == nil || !strings.Contains(err.Error(), "409") || strings.Contains(err.Error(), "SECRET") || !deleted {
		t.Fatalf("deleted %v, error %v", deleted, err)
	}
}

func TestWireRecordedRequest(t *testing.T) {
	for _, raw := range []string{
		`{"method":"GET","url":"/bad%SECRET"}`,
		`{"method":"GET","url":"/?secret=%SECRET"}`,
		`{"method":"GET","url":"/","headers":{"SECRET":false}}`,
		`{"method":"GET","url":"/","bodyAsBase64":"%SECRET"}`,
	} {
		if _, err := (wireEvent{Request: json.RawMessage(raw)}).recorded(); err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("expected safe request error, got %v", err)
		}
	}
	e := wireEvent{Request: json.RawMessage(`{"method":"POST","url":"/","body":"text"}`)}
	got, err := e.recorded()
	if err != nil || string(got.Body) != "text" {
		t.Fatalf("body %q, err %v", got.Body, err)
	}
}

func TestWirePlainTextAndCancellation(t *testing.T) {
	text := "hello"
	r := route{Method: "POST", Path: "/", BodyText: &text}
	req, err := wireRequest(r)
	if err != nil || !reflect.DeepEqual(req["bodyPatterns"], []map[string]string{{"equalTo": text}}) {
		t.Fatalf("pattern %+v, error %v", req, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := wiremock("invalid").enable(ctx, r, []reply{{Status: 200}}); !errors.Is(err, context.Canceled) {
		t.Errorf("expected cancellation, got %v", err)
	}
}

func TestWireJournalRejectsPartialCounts(t *testing.T) {
	const event = `{"id":"11111111-1111-4111-8111-111111111111","stubMapping":{"id":"mine"}}`
	for _, journal := range []string{
		`{"requests":[` + event + `],"meta":{"total":2}}`,
		`{"requests":[` + event + `,` + event + `]}`,
		`{"requests":[` + event + `,{"id":"22222222-2222-4222-8222-222222222222",
        "stubMapping":{"id":"mine"},"request":{"method":"GET","url":"/?key=%SECRET"}}]}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeAdminResponse(t, w, journal)
		}))
		stub := wireStub{server: wiremock(srv.URL), ids: []string{"mine"}}
		got, err := stub.calls(t.Context())
		srv.Close()
		if err == nil || len(got) > 0 || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("expected a safe error without partial results, got %v and %v", got, err)
		}
	}
}
