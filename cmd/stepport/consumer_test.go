package main

import (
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
			want: "Checked 24 scenarios, 236 steps.\n",
		},
		{
			name: "notifications inherit the feature tag",
			dir:  "../../acceptance",
			args: []string{"check", "--config", "notifications.yaml", "--tags", "@needs-notifications", "features"},
			want: "Checked 2 scenarios, 37 steps.\n",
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
		code := run([]string{"check", "--tags", "@P99", "features"}, &stdout, &stderr)
		if code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "no scenarios selected") {
			t.Fatalf("expected empty selection error, got exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
		}
	})
}
