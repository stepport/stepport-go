<a id="overview"></a>
# Run a scenario

Use Go 1.26 from the repository root. The [example](../../examples/core/core_test.go)
runs the same [feature](../../examples/core/features/identity.feature) twice,
once with a StepPort extension and once with a native Godog step. It needs
no containers or services.

```sh
go test -v ./examples/core
```

<a id="standalone"></a>
## Standalone test

The built-in `context.uuid` step saves a new UUID. The example registers
`checks{}` to verify the value. Configure the suite before using it.

```go
func TestStandalone(t *testing.T) {
    suite := stepport.New(stepport.WithConfig("stepport.yaml"))
    suite.Use(checks{})
    suite.Run(t)
}
```

`Run` reads `features/` relative to the test package unless you pass
`WithPaths`. It skips `@expected-failure`, checks the selected steps before
setup and executes sequentially in strict mode. It fails on an empty selection.

<a id="existing"></a>
## Existing Godog test

Keep your runner and custom steps. In this excerpt `verifyValue` is your
handler. Register the suite inside each scenario initializer. Validate
before running so configuration errors surface even with no scenarios.

```go
suite := stepport.New()
if err := suite.Validate(); err != nil {
    t.Fatal(err)
}
runner := godog.TestSuite{
    Name: "identity",
    ScenarioInitializer: func(sc *godog.ScenarioContext) {
        suite.Register(sc)
        sc.Step(`^I have a value named "([^"]+)"$`, verifyValue)
    },
    Options: &godog.Options{
        TestingT: t, Format: "progress", Strict: true,
        Concurrency: 1, Paths: []string{"features"},
    },
}
if status := runner.Run(); status != 0 {
    t.Fatalf("Godog exited with status %d", status)
}
```

Godog sees native registrations. Use `Strict: true` so overlapping native
definitions fail at execution. StepPort cannot enumerate those definitions
or validate them before the scenario starts.

<a id="extensions"></a>
## Write an extension

Implement `Name() string` and `Register(*stepport.Registry) error`.
Use `Registry.Step` with an ID prefixed by the extension name, a
[pattern](design.md#grammar), usage and a matching example. The handler
receives a context and `Arguments` with ordered strings, digit sequences
and an optional table or Doc String. Parse numbers according to the operation.

`Validate` rejects duplicate owners, IDs and definitions. `Match` checks
one concrete text and identifies overlapping candidates and registration
sites. `Catalogue` returns a copy in registration order. See
[the tested catalogue example](../../examples/core/core_test.go) for rendering.

Setup hooks registered with `Registry.Before` run in order. For private
resources return a context derived with `context.WithValue` and a private
key type. Register `Scenario.Cleanup` as soon as a resource is acquired.
Cleanup runs in reverse order even on setup or step failure. It keeps
context values without cancellation. Bound external cleanup with its own
deadline. Cleanup errors are reported alongside the original error.

<a id="state"></a>
## Share values between steps

Get the current scenario with `sc, ok := stepport.FromContext(ctx)`.
Use `Set`, `Get` and `Delete` for root keys. Use `Resolve("payments[0].id")`
for fields and zero-based indices. Root keys cannot contain dots, brackets
or outer whitespace. A stored null returns `nil, true`. Absence returns
`nil, false`. Objects (`map[string]any`) and arrays (`[]any`) are copied on
write and read. Use `json.Number` to preserve decimal precision.
See [portable cases](../../spec/context.json).

Use `Now`, `UUID` and `RandomInt(max)` for time, version 4 UUIDs and integers
in [0, max). Supply `WithClock` and `WithRandom` for reproducible tests.
The byte stream belongs to the suite. Use one scenario at a time.

<a id="config"></a>
## Configure an extension

`WithConfig` opts into one YAML mapping. The core reserves `fixtures` for
a path and `assertions` for [fixture comparisons](assertions.md#options) and
[waiting](assertions.md#wait).
Each extension claims its own section by calling `Registry.Config`
with a pointer to a struct with simple YAML tags. Absent fields keep their
defaults. Unknown sections, unknown struct fields, duplicates, aliases and
invalid types fail validation.

```yaml
checks:
  allowNull: false
```

For an existing scalar, `STEPPORT_CHECKS__ALLOWNULL=true` overrides the
example above. Uppercase each path segment, replace hyphens with underscores
and join with `__`. Array indices start at zero. Overrides take precedence
over explicit `${env.NAME}` references, which resolve once and fail if
missing. Other placeholders remain untouched. See the
[configuration cases](../../spec/config.json).

StepPort masks known credentials and resolved environment values in its
diagnostics and standalone failure reports. Keep secrets out of features,
examples and attachments. The filter cannot cover arbitrary encodings,
native step logs, Godog parser output or third-party formatters. In an
existing suite you control the output and must apply your own safeguards.
