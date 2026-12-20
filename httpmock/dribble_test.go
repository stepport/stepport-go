package httpmock

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stepport/stepport-go"
)

func TestDribbleContract(t *testing.T) {
	data, err := os.ReadFile("../spec/http-resilience.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples struct {
		Dribble []struct {
			Name                 string
			Reply                map[string]any
			Valid                bool
			Chunks, Milliseconds int
		}
	}
	if err := json.Unmarshal(data, &examples); err != nil || len(examples.Dribble) == 0 {
		t.Fatal("missing dribble contract")
	}
	for _, tc := range examples.Dribble {
		t.Run(tc.Name, func(t *testing.T) {
			r, err := parseReply(tc.Reply, new(stepport.Scenario))
			if !tc.Valid {
				if err == nil || strings.Contains(err.Error(), "PRIVATE") {
					t.Fatalf("expected a safe rejection, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			config, ok := wireResponse(r)["chunkedDribbleDelay"].(map[string]any)
			if !ok || config["numberOfChunks"] != tc.Chunks || config["totalDuration"] != int64(tc.Milliseconds) {
				t.Fatalf("unexpected WireMock delay %v", config)
			}
		})
	}
	if err := suite(t, `httpmock:
  providers: {bank: {type: wiremock, url: 'http://localhost'}}
  mocks:
    head:
      provider: bank
      request: {method: HEAD, path: /pay}
      response: {status: 200, bodyText: abc, dribble: {chunks: 2, duration: 1s}}`).Validate(); err == nil {
		t.Fatal("HEAD cannot deliver a body")
	}
}

func TestDribbleJournalCannotProveDelivery(t *testing.T) {
	stub, event := attemptFixture()
	stub.dribbled = map[string]bool{event.StubMapping.ID: true}
	call, err := stub.attempt(event)
	if err != nil || call.request.Method == "" || call.timed || call.responseErr == nil {
		t.Fatal("expected a recorded request without completion evidence")
	}
	if err := serviceMinimum.providerTime([]recordedAttempt{call}, 0, "0ms"); err == nil {
		t.Fatal("reported a duration for asynchronous delivery")
	}
}
