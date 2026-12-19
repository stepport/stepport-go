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
contracts each define their own `step` and `stepCases`. A Go suite recognises
[`postgresql.row`](postgresql.md#read) or [`redis.record`](redis.md#read)
only after registering the corresponding extension. The CLI uses the built-in
catalogue.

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
