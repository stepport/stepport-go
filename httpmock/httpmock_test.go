package httpmock

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
)

const settings = `httpmock:
  providers:
    customer: {type: wiremock, url: "${env.MOCK_URL}"}
  mocks:
    lookup:
      provider: customer
      request: {method: GET, path: "/customers/${id}"}
      response: {status: 200, json: {id: "${id}", amount: 0.10000000000000000001, date: 2026-01-01}}
`

func suite(t *testing.T, yaml string) *stepport.Suite {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stepport.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	s := stepport.New(stepport.WithConfig(path), stepport.WithRandom(bytes.NewReader(make([]byte, 32))))
	s.Use(New())
	return s
}

func writeAdminResponse(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := fmt.Fprint(w, body); err != nil {
		t.Errorf("write test admin response: %v", err)
	}
}

func TestInvalidConfig(t *testing.T) {
	t.Setenv("MOCK_URL", "http://localhost")
	for _, tc := range []struct{ old, replacement, want string }{
		{"wiremock", "other", "providers.customer.type"},
		{"${env.MOCK_URL}", "http://user:pass@example.org", "providers.customer.url"},
		{"provider: customer", "provider: other", "mocks.lookup.provider"},
		{"method: GET", "method: NOT VALID", "mocks.lookup.request.method"},
		{"/customers/", "customers/", "mocks.lookup.request"},
		{"status: 200", "status: 999", "mocks.lookup.response.status"},
	} {
		s := suite(t, strings.Replace(settings, tc.old, tc.replacement, 1))
		if err := s.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("want %q, got %v", tc.want, err)
		}
	}
}

func TestScopedMockLifecycle(t *testing.T) {
	const scenario = `
Scenario: lookup
  Given I generate a UUID as "id"
  And the HTTP mock "lookup" is enabled
  Then the HTTP mock "lookup" should have been called once
`
	const customer = "00000000-0000-4000-8000-000000000000"
	const event = "11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		name, want string
		calls      int
		wait       string
	}{
		{"success", "", 1, ""},
		{"missing", "expected 1 call, got 0", 0, ""},
		{"duplicate", "expected 1 call, got 2", 2, ""},
		{"arrival", "", 1, `should receive a call within "2s"`},
		{"forbidden", "expected 0 calls, got 1", 1, `should receive no calls for "2s"`},
		{"timeout", "condition not met", 0, `should receive a call within "100ms"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var id string
			var mappings, deleted, events []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch r.Method + " " + r.URL.RequestURI() {
				case "POST /__admin/mappings":
					var m struct {
						ID       string
						Request  struct{ Method, URLPath string }
						Response struct {
							Status int
							Body   string
						}
					}
					var body struct {
						ID, Date string
						Amount   json.Number
					}
					if err := json.NewDecoder(r.Body).Decode(&m); err != nil ||
						m.ID == "" || m.ID == id || m.ID == customer || m.Request.Method != "GET" ||
						m.Request.URLPath != "/customers/"+customer || m.Response.Status != 200 ||
						json.Unmarshal([]byte(m.Response.Body), &body) != nil || body.ID != customer ||
						body.Amount != "0.10000000000000000001" || body.Date != "2026-01-01" {
						t.Errorf("unexpected mapping %+v: %v", m, err)
					}
					id = m.ID
					mappings = append(mappings, id)
					w.WriteHeader(http.StatusCreated)
				case "GET /__admin/requests?matchingStub=" + id:
					var calls []string
					for i := range tc.calls {
						calls = append(calls, fmt.Sprintf(`{"id":"%d%s","stubMapping":{"id":"%s"}}`, i, event[1:], id))
					}
					writeAdminResponse(t, w, fmt.Sprintf(`{"requests":[%s]}`, strings.Join(calls, ",")))
				case "DELETE /__admin/mappings/" + id:
					deleted = append(deleted, id)
				case "DELETE /__admin/requests/0" + event[1:], "DELETE /__admin/requests/" + event:
					events = append(events, r.URL.Path)
				default:
					t.Errorf("unexpected WireMock operation %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer srv.Close()
			t.Setenv("MOCK_URL", srv.URL+"/")
			s := suite(t, settings)
			if err := s.Validate(); err != nil {
				t.Fatal(err)
			}
			var report bytes.Buffer
			feature := "Feature: mocks\n" + scenario + scenario
			if tc.wait != "" {
				feature = strings.ReplaceAll(feature, "should have been called once", tc.wait)
			}
			status := godog.TestSuite{
				ScenarioInitializer: s.Register,
				Options: &godog.Options{
					Output: &report, Format: "progress", Strict: true, NoColors: true,
					FeatureContents: []godog.Feature{{Name: "mock.feature", Contents: []byte(feature)}},
				},
			}.Run()
			if (status == 0) != (tc.want == "") || !strings.Contains(report.String(), tc.want) {
				t.Fatalf("exit %d: %s", status, report.String())
			}
			mu.Lock()
			defer mu.Unlock()
			if len(mappings) != 2 || !slices.Equal(mappings, deleted) || len(events) != 2*tc.calls {
				t.Fatalf("created %v, removed %v, events %v", mappings, deleted, events)
			}
		})
	}
}

func TestJournalCleanupRejectsUntrustedEvents(t *testing.T) {
	for _, journal := range []string{
		`{"requests":[],"requestJournalDisabled":true}`,
		`{"requests":[{"id":"11111111-1111-4111-8111-111111111111","stubMapping":{"id":"foreign"}}]}`,
		`{"requests":[{"id":"../mappings","stubMapping":{"id":"mine"}}]}`,
		"malformed SECRET",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method + " " + r.URL.RequestURI() {
			case "DELETE /__admin/mappings/mine":
			case "GET /__admin/requests?matchingStub=mine":
				writeAdminResponse(t, w, journal)
			default:
				t.Errorf("unexpected deletion or lookup: %s %s", r.Method, r.URL)
			}
		}))
		stub := wireStub{server: wiremock(srv.URL), ids: []string{"mine"}}
		err := stub.remove(t.Context())
		srv.Close()
		if err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("expected a safe journal error, got %v", err)
		}
	}
}

func TestAdminRejectsRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/__admin/mappings" {
			t.Error("unexpected redirect")
		}
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(http.StatusTemporaryRedirect)
		writeAdminResponse(t, w, "SECRET")
	}))
	defer srv.Close()
	_, err := wiremock(srv.URL).enable(t.Context(), route{Method: "GET", Path: "/path"}, []reply{{Status: 200}})
	if err == nil || !strings.Contains(err.Error(), "307") || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("expected a safe redirect error, got %v", err)
	}
}

func TestCleanupOnLostCreateResponse(t *testing.T) {
	var mu sync.Mutex
	var created, deleted string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method + " " + r.URL.RequestURI() {
		case "POST /__admin/mappings":
			var m struct{ ID string }
			if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
				t.Error(err)
			}
			created = m.ID
			panic(http.ErrAbortHandler) // Drop the connection after accepting the mapping.
		case "DELETE /__admin/mappings/" + created:
			deleted = created
		case "GET /__admin/requests?matchingStub=" + created:
			writeAdminResponse(t, w, `{"requests":[]}`)
		default:
			t.Errorf("unexpected operation: %s %s", r.Method, r.URL)
		}
	}))
	defer srv.Close()
	_, err := wiremock(srv.URL).enable(t.Context(), route{Method: "GET", Path: "/path"}, []reply{{Status: 200}})
	mu.Lock()
	defer mu.Unlock()
	if !errors.Is(err, errNoResponse) || created == "" || deleted != created {
		t.Fatalf("created %q, deleted %q, error %v", created, deleted, err)
	}
}
