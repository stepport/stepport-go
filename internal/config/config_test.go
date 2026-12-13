package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stepport/stepport-go/internal/config"
)

func file(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stepport.yaml")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOptionalConfig(t *testing.T) {
	for _, path := range []string{"", file(t, "fixtures: examples")} {
		cfg, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		target := struct{ Retries int }{Retries: 3}
		if err := cfg.Decode("absent", &target); err != nil || target.Retries != 3 {
			t.Fatalf("absent section changed defaults: %+v, %v", target, err)
		}
		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}
		for _, invalid := range []any{nil, (*struct{})(nil), target, new(int)} {
			if cfg.Decode("absent", invalid) == nil {
				t.Errorf("accepted %T", invalid)
			}
		}
	}
}

func TestNestedConfig(t *testing.T) {
	t.Setenv("STEPPORT_PROBE__CALLS__0__CODE", "201")
	t.Setenv("STEPPORT_PROBE__TEXT", "{admin: true}\n")
	t.Setenv("PART_ONE", "a")
	t.Setenv("PART_TWO", "b")
	cfg, err := config.Load(file(t, `probe:
  calls:
    - code: 200
      timeout: 500ms
  text: "${env.UNUSED}"
  label: "${env.PART_ONE}:${env.PART_TWO}/${uuid()}"`))
	if err != nil {
		t.Fatal(err)
	}
	var target struct {
		Calls []struct {
			Code    int
			Timeout time.Duration
		}
		Label, Text string
		Retries     int
	}
	target.Retries = 1
	if err := cfg.Decode("probe", &target); err != nil {
		t.Fatal(err)
	}
	if len(target.Calls) != 1 || target.Calls[0].Code != 201 || target.Calls[0].Timeout != 500*time.Millisecond || target.Retries != 1 ||
		target.Text != "{admin: true}\n" || target.Label != "a:b/${uuid()}" {
		t.Fatalf("unexpected configuration: %+v", target)
	}
}

func TestConfigSecrets(t *testing.T) {
	t.Setenv("PROBE_VALUE", "from-env")
	t.Setenv("STEPPORT_PROBE__LABEL", "from-override")
	cfg, err := config.Load(file(t, `probe:
  input: "${env.PROBE_VALUE}"
  label: overridden
  headers:
    Authorization: Bearer auth-marker
    X-API-Key: api-marker
  password: password-marker
  baseURL: https://user:user-password@example.test/search?access_token=query%2Fmarker&other=public`))
	if err != nil {
		t.Fatal(err)
	}
	secrets := cfg.Secrets()
	for _, secret := range []string{"from-env", "from-override", "auth-marker", "api-marker", "password-marker", "user-password", "query/marker"} {
		if !slices.Contains(secrets, secret) {
			t.Errorf("missing marker %q", secret)
		}
	}
	if slices.Contains(secrets, "public") {
		t.Error("unrelated query value treated as a credential")
	}
}

func TestConfigurationDiagnostics(t *testing.T) {
	const sentinel = "SENSITIVE_SENTINEL"
	t.Setenv("STEPPORT_PROBE__HEADERS__X_API", sentinel)
	t.Setenv("PROBE_NAME", sentinel)
	for _, tc := range []struct{ text, location string }{
		{"probe: [SENSITIVE_SENTINEL", "line"},
		{"probe: {}\n---\nprobe: {}", "single"},
		{"probe: &base {}\nother: *base", "other"},
		{"probe:\n  attempts: SENSITIVE_SENTINEL", ":2:13: probe.attempts"},
		{"probe:\n  attempts: 1.5", "probe.attempts"},
		{"probe:\n  attempts: null", "probe.attempts"},
		{"probe:\n  name: 42", "probe.name"},
		{"probe:\n  name: '${env.}'", "probe.name"},
		{"probe:\n  name: '${${env.PROBE_NAME}}'", "nested environment reference"},
		{"probe:\n  headers:\n    x-api: SENSITIVE_SENTINEL\n    x_api: ignored", "ambiguous"},
		{"probe:\n  headers: {count: 42}", "probe.headers.count"},
		{"probe:\n  names: [a, 3]", "probe.names[1]"},
		{"probe: {}\nprobe: SENSITIVE_SENTINEL", "duplicate"},
	} {
		t.Run(tc.location, func(t *testing.T) {
			path := file(t, tc.text)
			cfg, err := config.Load(path)
			if err == nil {
				var opts struct {
					Attempts int
					Name     string
					Names    []string
					Headers  map[string]string
				}
				err = cfg.Decode("probe", &opts)
			}
			if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), tc.location) || strings.Contains(err.Error(), sentinel) {
				t.Fatalf("expected safe diagnostic at %s, got %v", tc.location, err)
			}
		})
	}
}

func TestTemplateFieldsPreserveEnvironmentData(t *testing.T) {
	t.Setenv("PROBE_VALUE", "${env.OTHER}/$${uuid()}")
	t.Setenv("PROBE_DOLLAR", "$")
	t.Setenv("STEPPORT_PROBE__PATH", "/${uuid()}")
	cfg, err := config.Load(file(t, `probe:
  raw: "${env.PROBE_VALUE}"
  literal: "prefix/$${env.UNKNOWN}/suffix"
  path: "${env.UNUSED}"
  headers:
    Trace: "a/${env.PROBE_VALUE}/${requestId}/b"
    Literal: "$${env.UNKNOWN}"
    Edge: "${env.PROBE_DOLLAR}${requestId}"
    Normal: "${requestId}"
  calls:
    - json:
        data: ["${env.PROBE_VALUE}", "${env.PROBE_DOLLAR}{uuid()}", true]
`))
	if err != nil {
		t.Fatal(err)
	}
	var target struct {
		Raw, Literal string
		Path         string            `stepport:"template"`
		Headers      map[string]string `stepport:"template"`
		Calls        []struct {
			JSON any `stepport:"template"`
		}
	}
	if err := cfg.Decode("probe", &target); err != nil {
		t.Fatal(err)
	}
	if target.Raw != "${env.OTHER}/$${uuid()}" || target.Literal != "prefix/${env.UNKNOWN}/suffix" {
		t.Fatal("unexpected expansion of plain fields")
	}
	const quoted = "$${env.OTHER}/$$$${uuid()}"
	if target.Path != "/$${uuid()}" || target.Headers["Trace"] != "a/"+quoted+"/${requestId}/b" ||
		target.Headers["Literal"] != "$${env.UNKNOWN}" || target.Headers["Normal"] != "${requestId}" ||
		target.Headers["Edge"] != "$$${requestId}" {
		t.Fatal("environment data changed the template")
	}
	items := target.Calls[0].JSON.(map[string]any)["data"].([]any)
	if items[0] != quoted || items[1] != "$${uuid()}" || items[2] != true {
		t.Fatal("template tag did not reach the nested array")
	}
	for _, value := range []string{target.Raw, quoted, "/${uuid()}", "/$${uuid()}"} {
		if !slices.Contains(cfg.Secrets(), value) {
			t.Error("missing raw or escaped environment secret")
		}
	}
}
