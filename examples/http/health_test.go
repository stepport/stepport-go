package health_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/cucumber/godog"
	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/httpclient"
)

func healthSuite(t *testing.T) *stepport.Suite {
	t.Helper()
	// A StepPort override would take precedence over EXAMPLE_URL.
	if _, set := os.LookupEnv("STEPPORT_HTTPCLIENT__BASEURL"); set {
		t.Fatal("unset STEPPORT_HTTPCLIENT__BASEURL before running the example")
	}
	if _, set := os.LookupEnv("EXAMPLE_URL"); !set {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]string{"status": "UP"}); err != nil {
				t.Error(err)
			}
		})
		server := httptest.NewServer(mux)
		t.Cleanup(server.Close)
		t.Setenv("EXAMPLE_URL", server.URL)
	}
	suite := stepport.New(stepport.WithConfig("stepport.yaml"))
	suite.Use(httpclient.New())
	return suite
}

func TestStandalone(t *testing.T) {
	healthSuite(t).Run(t)
}

func TestExistingGodog(t *testing.T) {
	suite := healthSuite(t)
	if err := suite.Validate(); err != nil {
		t.Fatal(err)
	}
	var ran bool
	runner := godog.TestSuite{
		Name: "health",
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			suite.Register(sc)
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				ran = true
				return ctx, nil
			})
		},
		Options: &godog.Options{
			TestingT: t, Format: "progress", Strict: true,
			Concurrency: 1, Paths: []string{"features"},
		},
	}
	if status := runner.Run(); status != 0 {
		t.Fatalf("Godog exited with status %d", status)
	}
	if !ran {
		t.Fatal("no health scenario ran")
	}
}
