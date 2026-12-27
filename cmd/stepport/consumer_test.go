package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func clearOverrides(t *testing.T) {
	t.Helper()
	// Clear inherited overrides so every configured destination points at
	// the request counter. Setenv restores the original values on cleanup.
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "STEPPORT_") {
			t.Setenv(key, "")
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestCheckConsumerFeatures(t *testing.T) {
	clearOverrides(t)
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(func() {
		server.Close()
		if got := requests.Load(); got != 0 {
			t.Errorf("check sent %d HTTP requests, want none", got)
		}
	})
	for _, key := range []string{"EXAMPLE_URL", "APP_URL", "BANK_URL", "CUSTOMER_URL", "NOTIFICATION_URL"} {
		t.Setenv(key, server.URL)
	}
	t.Setenv("PLAYGROUND_TOKEN", "synthetic")

	for _, tc := range []struct {
		name string
		dir  string
		args []string
		want string
	}{
		{
			name: "HTTP quickstart with defaults",
			dir:  "../../examples/http",
			args: []string{"check"},
			want: "Checked 1 scenario, 3 steps.\n",
		},
		{
			name: "authorization includes background",
			dir:  "../../acceptance",
			args: []string{"check", "--tags", "@P01", "features"},
			want: "Checked 1 scenario, 8 steps.\n",
		},
		{
			name: "base payments",
			dir:  "../../acceptance",
			args: []string{"check", "--tags", "~@expected-failure && ~@needs-notifications", "features"},
			want: "Checked 68 scenarios, 850 steps.\n",
		},
		{
			name: "notifications inherit the feature tag",
			dir:  "../../acceptance",
			args: []string{"check", "--config", "notifications.yaml", "--tags", "@needs-notifications", "features"},
			want: "Checked 4 scenarios, 66 steps.\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(tc.dir)
			var stdout, stderr strings.Builder
			code := run(tc.args, &stdout, &stderr)
			if code != 0 || stdout.String() != tc.want || stderr.Len() != 0 {
				t.Fatalf("exit %d, stdout %q, stderr %q, want success with %q", code, stdout.String(), stderr.String(), tc.want)
			}
		})
	}

	t.Run("empty payment selection", func(t *testing.T) {
		t.Chdir("../../acceptance")
		var stdout, stderr strings.Builder
		code := run([]string{"check", "--tags", "@P01 && ~@P01", "features"}, &stdout, &stderr)
		if code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "no scenarios selected") {
			t.Fatalf("expected empty selection error, got exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
		}
	})
}

func TestPaymentTagSelection(t *testing.T) {
	clearOverrides(t)
	t.Chdir(t.TempDir())
	writeFile(t, "stepport.yaml", "{}")

	// Distinct step counts expose both prefix matches and truncated IDs.
	ids := []string{"P10", "P99", "P100", "P1000"}
	var feature strings.Builder
	feature.WriteString("@needs-authorization\nFeature: Payment tag selection\n")
	for i, id := range ids {
		fmt.Fprintf(&feature, "  @%s\n  Scenario: Select %s\n", id, id)
		for j := range i + 1 {
			fmt.Fprintf(&feature, "    Given I generate a UUID as \"item%d\"\n", j)
		}
	}
	writeFile(t, "payments.feature", feature.String())

	snippets := make(map[string]int)
	for _, step := range passingSteps(t, "payments.feature") {
		snippets[step.scenario]++
	}
	for i, id := range ids {
		if snippets[id] != i+1 {
			t.Errorf("%s: found %d steps in the snippet corpus, want %d", id, snippets[id], i+1)
		}
		want := fmt.Sprintf("Checked 1 scenario, %d step", i+1)
		strictRun(t, 0, want, "check", "--tags", "@"+id, "payments.feature")
	}
}
