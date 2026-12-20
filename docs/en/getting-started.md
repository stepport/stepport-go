<a id="overview"></a>
# Your first HTTP scenario

Use Git, tar and the latest Go 1.26 patch (at least 1.26.12). If you need a
checkout, run `git clone https://github.com/stepport/stepport-go.git` and
`cd stepport-go`. The [HTTP example](../../examples/http) needs no Docker
or external services. Start in a shell without `STEPPORT_` overrides.

```sh
unset EXAMPLE_URL STEPPORT_HTTPCLIENT__BASEURL
go test -count=1 -v ./examples/http
```

The [feature](../../examples/http/features/health.feature) uses only built-in
HTTP client steps.

```gherkin
Feature: Service health

  Scenario: The service is up
    When I send an HTTP request to "health"
    Then the HTTP response status should be 200
    And the HTTP response body should match "health.json"
```

The [configuration](../../examples/http/stepport.yaml) maps `health` to
`GET /health`. The [fixture](../../examples/http/fixtures/health.json) requires
`{"status":"UP"}`. Both tests start a temporary HTTP server by default.

<a id="consumer"></a>
## Install the CLI and library

The [v0.4.0 candidate](release-notes.md) uses the
[commit that added Redis](https://github.com/stepport/stepport-go/commit/860eb27d08a4df6ab7fd5d1a4670a44168af1691).
For the published [v0.3.0](https://github.com/stepport/stepport-go/releases/tag/v0.3.0),
set `revision=v0.3.0` in the first line. Both versions support this HTTP
example and the PostgreSQL assertion. Redis requires the candidate.

Start in a full clone. Use the same shell throughout so `revision` and
`consumer` stay available. The example uses a new module without a local
`replace`.

```sh
revision=860eb27d08a4df6ab7fd5d1a4670a44168af1691
consumer=$(mktemp -d)
git archive "${revision}:examples/http" | tar -xf - -C "$consumer"
cd "$consumer"
export GOWORK=off
unset EXAMPLE_URL STEPPORT_HTTPCLIENT__BASEURL
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$consumer/bin/stepport"
go mod init example.test/health
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
go list -m github.com/stepport/stepport-go github.com/cucumber/godog
go test -count=1 -v ./...
```

Compare the StepPort version in the binary's `mod` line with `go list -m`.
Both should show the same Go pseudo-version ending in `-860eb27d08a4`
for the candidate, or `v0.3.0` for the published release.

Expect `TestStandalone` and `TestExistingGodog` to pass. Keep one approach in
your project. In [health_test.go](../../examples/http/health_test.go), the
standalone test calls `suite.Run(t)`. The other test registers StepPort in
the Godog scenario initializer. You can keep [existing steps](core.md#existing)
there. Neither approach imports the acceptance suite.

In an existing module, copy the feature, fixture, configuration and the test
you chose into one test package. Keep the directory layout. Run
`go get "github.com/stepport/stepport-go@$revision"` with the same revision,
then `go mod tidy` and check the selected versions of StepPort and Godog.
Skip `go mod init`.

<a id="offline"></a>
## Check the example offline

From the consumer directory, `check` and `run` read `stepport.yaml` and
`features/` by default. Use `--config FILE` to select another configuration.
Set `EXAMPLE_URL` for this example. A [`STEPPORT_` override](core.md#config)
takes precedence over YAML values, including `${env.EXAMPLE_URL}`. Keep
`STEPPORT_HTTPCLIENT__BASEURL` unset because the Go example rejects it.

```sh
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check
"$consumer/bin/stepport" snippets > "$consumer/stepport.code-snippets"
```

Expect `Checked 1 scenario, 3 steps.` and a [VS Code JSON file](snippets.md).
Neither command sends requests. [Offline checks](check.md#limits) validate
the selected steps without loading their fixtures.

<a id="service"></a>
## Run against a test service

Use a running test service with the same health contract. To try the
[Playground](https://github.com/stepport/stepport-playground/blob/32356f1fb97abb5fa043a48d43616f5cdcfe7830/docs/en/index.md#run), start its Compose stack in a separate terminal and
leave it running. The disposable payment runner uses temporary ports and
shuts down after the tests. From the consumer module, use the base URL
without `/health`. The CLI and Go test each send one request.

```sh
export EXAMPLE_URL=http://127.0.0.1:9090
"$consumer/bin/stepport" run
go test -count=1 -v -run '^TestStandalone$' ./...
unset EXAMPLE_URL
```

If you started the Playground, stop your stack with `docker compose down`
in its directory after the test.

Expect `Passed 1 scenario, 3 steps.` and a passing Go test. The CLI exits
0 for success or help, 1 for an empty selection or a failure during
validation, execution, cleanup or output, and 2 for invalid usage.
For [JUnit XML](run.md#junit),
use `run --format junit` in place of `run` and preserve the exit status.
Keep secrets out of paths and configuration keys visible in diagnostics.
Use [HTTP mocks](http-mock.md) to test a payment with external dependencies.

<a id="candidate"></a>
## Compatibility and rollback

The v0.4.0 candidate preserves the v0.3.0 Go API, Godog v0.16.0,
[step catalogue](../../spec/steps.json), YAML configuration,
[fixtures and templates](resources.md) and matching rules. Run [HTTP client](http-client.md)
scenarios sequentially. Use the Go suite for custom steps.
Selectors implement the [documented subsets](assertions.md#selectors). Use dedicated
WireMock journals for [bounded observations](http-mock.md#waiting).

The 18 [HTTP mock steps](http-observations.md), 12 [measurement steps](http-measurements.md)
and four [transport failure steps](http-resilience.md) plus eight [stream steps](http-streams.md),
seven [download steps](http-downloads.md) and three [form steps](http-forms.md) require the CLI and
library from this checkout. The same applies to the eleven steps for
[metadata and contracts](http-semantics.md), [pages](http-pages.md),
[reports](http-reports.md) and [concurrency](http-concurrency.md).
Check for overlaps with your own steps.

The CLI and this HTTP example run without either storage driver. To try
[PostgreSQL](postgresql.md#read) or [Redis](redis.md#register), install the
extension at the same revision as the library. Review
[compatibility](index.md#compatibility) and keep the
[v0.3.0 rollback steps](release-notes.md#rollback) with your CI configuration.

This checkout tests [Playground 32356f1](https://github.com/stepport/stepport-playground/tree/32356f1fb97abb5fa043a48d43616f5cdcfe7830)
with WireMock 3.13.2-3. The Playground is versioned independently.
See its [image checks](https://github.com/stepport/stepport-playground/blob/32356f1fb97abb5fa043a48d43616f5cdcfe7830/docs/en/release.md#build)
and [rollback procedure](https://github.com/stepport/stepport-playground/blob/32356f1fb97abb5fa043a48d43616f5cdcfe7830/docs/en/release.md#rollback).
