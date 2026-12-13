<a id="overview"></a>
# Proposed step grammar and Go API

The [core guide](core.md) covers working registration and execution.
The HTTP extensions support the [payment example](payments.md#run).
The remaining grammar and [full YAML proposal](../../acceptance/proposal.yaml)
are for review. Use the runnable YAML for acceptance tests.
Use the [scenario checks](index.md#checks) to verify the language.

<a id="grammar"></a>
## How a step matches

The [draft catalogue](../../spec/steps.json) pairs each stable operation ID
with a pattern and any required argument. The prefix identifies the owner.
The step text must match exactly after Gherkin removes the keyword.
`{string}` accepts nonempty double-quoted text with `\"` and `\\` escapes.
`{int}` accepts unsigned ASCII digits. Values such as status ranges are
validated separately at runtime. These slots describe the portable examples,
without assuming a particular Godog expression implementation.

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
count is a snapshot. In the proposed waiting steps, a positive wait may finish early. A negative wait
must observe the whole window and fail on any matching call.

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

Register once per scenario context and keep the existing runner, options
and custom functions. Here the consumer supplies `verifyLedger`. Registration
must preserve other hooks and isolate scenario data. The suite must report
configuration or registration conflicts before any HTTP call.

```go
func TestExistingSuite(t *testing.T) {
    suite := paymentSuite()
    tests := godog.TestSuite{
        Name: "payments",
        ScenarioInitializer: func(sc *godog.ScenarioContext) {
            suite.Register(sc)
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
}
```
