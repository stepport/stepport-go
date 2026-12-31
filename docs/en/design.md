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

[PostgreSQL](../../spec/postgresql.json), [RabbitMQ](../../spec/rabbitmq.json),
[Redis](../../spec/redis.json) and [S3](../../spec/s3.json) each define an
[optional grammar](#optional-grammar). A Go suite recognises
[`postgresql.row`](postgresql.md#read), [`rabbitmq.send`](rabbitmq.md),
[`redis.record`](redis.md#read) or [`s3.present`](s3.md#bindings) only
after registering the corresponding extension. The CLI uses the built-in
catalogue by default. Select [storage](steps.md#storage),
[messaging](steps.md#messaging) or [object](steps.md#objects) steps for offline use.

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

<a id="scenario-ids"></a>
## Assign a payment scenario ID

Give each compiled scenario one ID unique across HTTP and all optional
suites. Keep P01–P104 stable. Use `@P01` through `@P99`, then `@P100`,
`@P101` and onward, including `@P1000`. Use ASCII digits and pad only
1–9. The checker rejects `@P00`, `@P1` and `@P0100`.

Count inherited tags when checking for one ID and one `@needs-…` prerequisite.
For an intentional failure, add `@expected-failure` and record the ID
without `@` and the final step ID in [diagnostics](../../spec/diagnostics.json).
The [HTTP runner](payments.md#run) counts only `acceptance/features/`.
Run optional scenarios in their own suites.

<a id="optional-grammar"></a>
## Add a form to an optional extension

Keep the original `step` object and append new forms to the optional
`additionalSteps` array. Omitting the array keeps the v0.6.0 contract.
Count the original once. Keep one shared `stepCases` array for the extension.
The [three-form sample](../../internal/cataloguetest/testdata/multiple.json)
and its [feature](../../internal/cataloguetest/testdata/multiple.feature)
exercise a synthetic owner, `sample`, in Go and Python. They stay outside
the 99 built-ins and the 20 optional forms in this checkout.

For a new extension, add its name to the sorted
[list of optional catalogues](../../spec/optional-catalogues.json) with
`spec/<owner>.json`, the Go registration and passing features in the same
change. Only list implemented owners. Use a lowercase name starting
with a letter, followed by letters, digits, underscores or hyphens.
The CLI's [offline definitions](../../cmd/stepport/catalogues.go)
cover all four owners. Each definition supplies a contract, a task
family, descriptions and its own checks. The CLI only accepts optional
forms with pattern slots and no Data Table or Doc String. Add checker and
editor support before publishing other argument shapes. Execution requires
the registered Go suite. `spec.RabbitMQCatalogue` provides the five forms
for messaging and `spec.S3Catalogue` the four object checks and one capture.
`spec.StorageCatalogue` remains specific to Redis and PostgreSQL.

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
3. Put the full example in a passing payment scenario under
   `acceptance/<owner>/features/`. Give each scenario exactly one
   `@needs-<owner>` tag and a unique [scenario ID](#scenario-ids).
   The compiled text, every cell or the complete Doc String and media type
   must match together. An inherited `@expected-failure` never counts.
   Include new runnable scenarios in the corresponding live acceptance runner.

From the repository root, with the [scenario dependencies](index.md#checks)
installed, check HTTP alone, each optional catalogue with HTTP and all
extensions together. Check owner names in alphabetical order and forms
in contract order. Both languages exercise `sample` alone and alongside
the real storage catalogues. These checks detect conflicts on concrete
examples without executing handlers, Docker or network calls. Only P30 and
P31 also require the original storage check after creation and replay.

[P86](../../acceptance/rabbitmq/features/payment.feature) uses
`@needs-rabbitmq` and the [observation steps](rabbitmq.md).
[P99–P104](../../acceptance/s3/features/reports.feature) use `@needs-s3`
and the [presence, absence, comparison, wait and capture steps](s3.md#run).

```sh
.venv/bin/python -B scripts/check_scenarios.py
.venv/bin/python -B -m unittest discover -s scripts -p 'test_scenarios.py'
go test -count=1 . ./cmd/stepport ./internal/cataloguetest ./acceptance/internal/catalogue ./acceptance/postgresql ./acceptance/redis ./acceptance/rabbitmq ./acceptance/s3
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
