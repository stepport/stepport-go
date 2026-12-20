<a id="overview"></a>
# Step grammar and Go API

The [core guide](core.md) covers registration and execution.
The [payment tests](payments.md#run) use separate configurations for
[ordinary requests](../../acceptance/stepport.yaml) and
[notifications](../../acceptance/notifications.yaml).
The [combined example](../../acceptance/proposal.yaml) is for design review.
Use the [scenario checks](index.md#checks) to verify the language.

<a id="grammar"></a>
## How a step matches

The [built-in catalogue](../../spec/steps.json) pairs each stable operation ID
with a pattern and any required argument. The prefix identifies the owner.
The step text must match exactly after Gherkin removes the keyword.
`{string}` accepts nonempty double-quoted text with `\"` and `\\` escapes.
`{int}` accepts unsigned ASCII digits. Values such as status ranges are
validated separately at runtime. These slots describe the portable examples,
without assuming a particular Godog expression implementation.

The [PostgreSQL](../../spec/postgresql.json) and [Redis](../../spec/redis.json)
contracts each define their own [optional grammar](#optional-grammar). A Go suite recognises
[`postgresql.row`](postgresql.md#read) or [`redis.record`](redis.md#read)
only after registering the corresponding extension. The CLI uses the built-in
catalogue by default. [Select optional forms](steps.md#storage) for offline use.

Use the operation's `name` and `value` Data Table for request options.
Keep repeated query rows in order. Options override defaults for one send,
then reset. Use a Doc String with a media label for an inline body and
`using` with a path relative to the fixture root for reusable content.
Resolve placeholders when a resource is used. A whole placeholder keeps its
type. A field selector must return one value from the latest response.

Enable only the mocks needed by a scenario. [Routing](http-mock.md#routing) uses the method,
path and any additional request criteria. Later assertions inspect the recorded request independently.
A singular request assertion requires exactly one call. Count from mock
activation, including calls before an assertion starts. Use the negative
form for zero, `once` for one and `{int} times` for two or more. An immediate
count is a snapshot. A [positive wait](http-mock.md#waiting) may finish early.
A negative check requires silence over the entire window.
Use [HTTP observations](http-observations.md) for a provider baseline,
checks on every request, fixture-based selection and bounded counts.

[Matching examples](../../spec/step-cases.json) include invalid syntax and
custom conflicts. A step with two candidates is ambiguous even if one is
more specific. The check covers concrete examples. Godog checks native steps at execution in strict mode.

<a id="optional-grammar"></a>
## Add a form to an optional extension

Keep the original `step` object and append new forms to the optional
`additionalSteps` array. Omitting the array keeps the v0.6.0 contract.
Count the original once. Keep one shared `stepCases` array for the extension.
The [three-form sample](../../internal/cataloguetest/testdata/multiple.json)
and its [feature](../../internal/cataloguetest/testdata/multiple.feature)
are test inputs only. Keep the 99 built-in forms independent of the readers.
When adding a storage form, update the CLI task description, supported
argument shapes and [offline checks](check.md#storage) together. The CLI
embeds the portable contracts. It cannot execute storage steps.

1. Give each form a unique, owner-qualified `id`, a unique `pattern` and
   a concrete `example` without the Gherkin keyword. Register the same
   ID, pattern and example in Go. Add a case whose `text` is that exact
   example and whose `expected` is the ID. Include invalid input with
   `expected` set to `undefined`.
2. For plain steps omit the argument fields. For `argument: table`, supply
   `columns` and `exampleTable` with the same header and at least one data
   row. Use strings and the same width for every row. For `argument: doc`,
   supply `exampleDoc` with `mediaType` (empty for an untyped Doc String)
   and `content`.
3. Put the full example in one passing payment scenario under the provider's
   `features` directory with its `@needs-redis` or `@needs-postgresql` tag.
   The compiled text, every cell or the complete Doc String and media type
   must match together. An inherited `@expected-failure` never counts.
   Include new runnable scenarios in the corresponding live acceptance runner.

From the repository root, with the [scenario dependencies](index.md#checks)
installed, check HTTP alone, each optional catalogue with HTTP and both
extensions together. These checks use local files and registrations only.
They need no Docker, reader credentials or network access once dependencies
are available. They detect conflicts on concrete examples without running
the handlers or enabling both stores on the service.

```sh
.venv/bin/python -B scripts/check_scenarios.py
.venv/bin/python -B -m unittest discover -s scripts -p 'test_scenarios.py'
go test -count=1 . ./internal/cataloguetest ./acceptance/internal/catalogue ./acceptance/postgresql ./acceptance/redis
```

<a id="standalone"></a>
## Start a Go test

The module is `github.com/stepport/stepport-go`. Choose one entry
point per suite. Run from the directory containing `stepport.yaml` and
`features/`. For standalone execution, include only P01 and its Background in this
directory. To select P01 from the full corpus, use the Godog runner below.

```go
func paymentSuite() *stepport.Suite {
    suite := stepport.New(stepport.WithConfig("stepport.yaml"))
    suite.Use(httpclient.New(), httpmock.New())
    return suite
}

func TestComponents(t *testing.T) {
    paymentSuite().Run(t)
}
```

<a id="existing"></a>
## Keep an existing Godog suite

Reuse `paymentSuite` above. Call `Validate` before starting Godog to catch
configuration and StepPort registration errors. For a sequential run, use
a `Before` hook to detect a filter that selects no scenarios. Keep native
steps in the initializer. Here `verifyLedger` is your handler.

Godog checks native step conflicts when the step runs in strict mode.
Earlier steps may already have sent requests.

```go
func TestExistingSuite(t *testing.T) {
    suite := paymentSuite()
    if err := suite.Validate(); err != nil {
        t.Fatal(err)
    }
    var ran bool
    tests := godog.TestSuite{
        Name: "payments",
        ScenarioInitializer: func(sc *godog.ScenarioContext) {
            suite.Register(sc)
            sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
                ran = true
                return ctx, nil
            })
            sc.Step(`^I verify my ledger$`, verifyLedger)
        },
        Options: &godog.Options{
            TestingT: t, Format: "progress", Paths: []string{"features"},
            Concurrency: 1, Strict: true, Tags: "@P01",
        },
    }
    if status := tests.Run(); status != 0 {
        t.Fatalf("Godog exited with status %d", status)
    }
    if !ran {
        t.Fatal("no scenario matched @P01")
    }
}
```
