package config_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stepport/stepport-go/internal/config"
)

type vectorResult struct {
	Fixtures string `json:"fixtures"`
	Example  struct {
		BaseURL string            `yaml:"baseURL" json:"baseURL"`
		Enabled bool              `yaml:"enabled" json:"enabled"`
		Retries int               `yaml:"retries" json:"retries"`
		Headers map[string]string `yaml:"headers" json:"headers"`
		Auth    struct {
			Token string `yaml:"token" json:"token"`
		} `yaml:"auth" json:"auth"`
	} `json:"example"`
}

func TestConfigVectors(t *testing.T) {
	data, err := os.ReadFile("../../spec/config.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name        string
		YAML        string
		Environment map[string]string
		Expected    *vectorResult
		ErrorPath   string
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("empty configuration corpus")
	}
	// Prevent local overrides from changing a vector. Setenv restores each
	// original variable when this test returns.
	for _, pair := range os.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		if strings.HasPrefix(key, "STEPPORT_") || key == "MISSING_CONFIG_TEST_VALUE" {
			t.Setenv(key, "")
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			for key, value := range tc.Environment {
				t.Setenv(key, value)
			}
			path := filepath.Join(t.TempDir(), "stepport.yaml")
			if err := os.WriteFile(path, []byte(tc.YAML), 0600); err != nil {
				t.Fatal(err)
			}
			var got vectorResult
			cfg, err := config.Load(path)
			if err == nil {
				got.Fixtures = cfg.Fixtures
				err = cfg.Decode("example", &got.Example)
			}
			if err == nil {
				err = cfg.Validate()
			}
			if tc.ErrorPath != "" {
				if err == nil || !strings.Contains(err.Error(), tc.ErrorPath) {
					t.Fatalf("expected error at %s, got %v", tc.ErrorPath, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(&got, tc.Expected) {
				t.Fatalf("got %+v, want %+v", got, tc.Expected)
			}
		})
	}
}
