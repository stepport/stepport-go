package stepport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

type extension struct {
	name     string
	register func(*Registry) error
}

func (e extension) Name() string               { return e.name }
func (e extension) Register(r *Registry) error { return e.register(r) }

func tempFile(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func feature(t *testing.T, body string) Option {
	return WithPaths(tempFile(t, "sample.feature", "Feature: sample\n"+body+"\n"))
}

func TestStandalone(t *testing.T) {
	type privateKey struct{}
	clock := time.Unix(100, 0)
	s := New(WithClock(func() time.Time { return clock }), WithRandom(bytes.NewReader(make([]byte, 32))),
		feature(t, `Scenario: repeated
  Given I generate a UUID as "user"
  When I remember "pay" 42
    """json
    {"key": "value"}
    """
  Then I retrieve "pay"
    | name  |
    | user  |
Scenario: repeated
  Given I generate a UUID as "user"
  When I remember "pay" 42
    """json
    {"key": "value"}
    """
  Then I retrieve "pay"
    | name  |
    | user  |
@expected-failure
Scenario: skipped
  Given an undefined step`))
	var visits int
	s.Use(extension{"writer", func(r *Registry) error {
		r.Before(func(ctx context.Context) (context.Context, error) {
			sc, _ := FromContext(ctx)
			if _, ok := sc.Get("value"); ok {
				return ctx, errors.New("state leaked")
			}
			return context.WithValue(ctx, privateKey{}, visits), nil
		})
		r.Step(Step{ID: "writer.put", Pattern: "I remember {string} {int}", Usage: "Write", Example: `I remember "value" 1`}, func(ctx context.Context, a Arguments) error {
			sc, _ := FromContext(ctx)
			if ctx.Value(privateKey{}) != visits || sc.Now() != clock || !slices.Equal(a.Values, []string{"pay", "42"}) ||
				a.DocString == nil || a.DocString.MediaType != "json" || a.Table != nil {
				return errors.New("invalid writer arguments")
			}
			return sc.Set("value", a.Values[0])
		})
		return nil
	}}, extension{"reader", func(r *Registry) error {
		r.Step(Step{ID: "reader.get", Pattern: "I retrieve {string}", Usage: "Read", Example: `I retrieve "value"`}, func(ctx context.Context, a Arguments) error {
			sc, _ := FromContext(ctx)
			got, _ := sc.Get("value")
			id, ok := sc.Get(a.Table.Rows[1].Cells[0].Value)
			if got != a.Values[0] || !ok || id != "00000000-0000-4000-8000-000000000000" {
				return fmt.Errorf("got %v, %v", got, id)
			}
			visits++
			return nil
		})
		return nil
	}})
	s.Run(t)
	if visits != 2 {
		t.Fatalf("got %d scenarios", visits)
	}
}

func TestLifecycle(t *testing.T) {
	for _, failure := range []string{"setup", "step", "cancel", "panic", "cleanup"} {
		t.Run(failure, func(t *testing.T) {
			var events []string
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s := New(feature(t, "Scenario: resource\n  Given a resource"))
			for _, name := range []string{"first", "second"} {
				s.Use(extension{name, func(r *Registry) error {
					r.Before(func(ctx context.Context) (context.Context, error) {
						events = append(events, "start "+name)
						sc, _ := FromContext(ctx)
						sc.Cleanup(func(ctx context.Context) error {
							events = append(events, "close "+name)
							if ctx.Err() != nil {
								t.Error("cleanup received canceled context")
							}
							if name == "second" {
								panic("close failed")
							}
							return errors.New("last failure")
						})
						if name == "second" && failure == "setup" {
							return ctx, errors.New("setup failed")
						}
						return ctx, nil
					})
					if name == "second" {
						r.Step(Step{ID: "second.run", Pattern: "a resource", Usage: "Run", Example: "a resource"}, func(ctx context.Context, _ Arguments) error {
							events = append(events, "step")
							switch failure {
							case "cancel":
								cancel()
								return ctx.Err()
							case "step":
								return errors.New("step failed")
							case "panic":
								panic("step panicked")
							}
							return nil
						})
					}
					return nil
				}})
			}
			err := s.run(ctx)
			expected := []string{"start first", "start second"}
			if failure != "setup" {
				expected = append(expected, "step")
			}
			expected = append(expected, "close second", "close first")
			if !slices.Equal(events, expected) {
				t.Errorf("order %v, expected %v", events, expected)
			}
			reason := map[string]string{"setup": "setup failed", "step": "step failed", "cancel": "context canceled", "panic": "step panicked", "cleanup": "cleanup"}
			for _, part := range []string{reason[failure], "close failed", "last failure"} {
				if err == nil || !strings.Contains(err.Error(), part) {
					t.Errorf("missing %q: %v", part, err)
				}
			}
		})
	}
}

func TestExistingGodog(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		var custom bool
		suite := New()
		test := godog.TestSuite{
			Name: "embedded",
			ScenarioInitializer: func(sc *godog.ScenarioContext) {
				suite.Register(sc)
				sc.Step("^a native step$", func(ctx context.Context) error {
					state, ok := FromContext(ctx)
					if !ok {
						return errors.New("missing context")
					}
					_, custom = state.Get("user")
					return nil
				})
				if conflict {
					sc.Step(`^I generate a UUID as "user"$`, func() { t.Error("ambiguous handler ran") })
				}
			},
			Options: &godog.Options{Strict: true, Concurrency: 1, Output: io.Discard, Format: "progress",
				FeatureContents: []godog.Feature{{Name: "native.feature", Contents: []byte(`Feature: adoption
Scenario: existing
  Given I generate a UUID as "user"
  Then a native step`)}},
			},
		}
		result := test.Run()
		if (result != 0) != conflict || custom == conflict {
			t.Fatalf("conflict=%v, status=%d, custom=%v", conflict, result, custom)
		}
	}
}

func TestConfigAndSanitizedReports(t *testing.T) {
	const secret = "sensitive-value-83921"
	t.Setenv("EXAMPLE_SECRET", secret)
	path := tempFile(t, "stepport.yaml", "fixtures: data\nexample:\n  password: ${env.EXAMPLE_SECRET}\n")
	s := New(WithConfig(path), feature(t, "Scenario: private\n  Given a credential"))
	s.Use(extension{"example", func(r *Registry) error {
		var cfg struct{ Password string }
		if err := r.Config(&cfg); err != nil {
			return err
		}
		if cfg.Password != secret || r.Fixtures() != "data" {
			return errors.New("incorrect configuration")
		}
		r.Step(Step{ID: "example.read", Pattern: "a credential", Usage: "Read", Example: "a credential"}, func(context.Context, Arguments) error {
			return fmt.Errorf("wrapped failure: %w", errors.New(cfg.Password))
		})
		return nil
	}})
	err := s.run(t.Context())
	if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "wrapped failure") ||
		!strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatal("unsafe or missing error report")
	}
}

func TestNativeStepDroppingContextStillCleansUp(t *testing.T) {
	cleaned := 0
	suite := New()
	suite.Use(extension{"resource", func(r *Registry) error {
		r.Before(func(ctx context.Context) (context.Context, error) {
			sc, _ := FromContext(ctx)
			sc.Cleanup(func(ctx context.Context) error {
				state, _ := FromContext(ctx)
				if state != sc {
					t.Error("lost the setup context")
				}
				cleaned++
				return nil
			})
			return ctx, nil
		})
		return nil
	}})
	runner := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			suite.Register(sc)
			sc.Step("^a broken callback$", func() context.Context { return context.Background() })
		},
		Options: &godog.Options{Strict: true, Concurrency: 1, Output: io.Discard, Format: "progress",
			FeatureContents: []godog.Feature{{Name: "broken.feature", Contents: []byte("Feature: test\nScenario: broken\n Given a broken callback\n")}},
		},
	}
	if runner.Run() == 0 || cleaned != 1 {
		t.Errorf("expected failed scenario and one cleanup, got %d cleanups", cleaned)
	}
}
