<a id="overview"></a>
# Your first HTTP scenario

Use Git and the latest Go 1.26 patch (at least 1.26.12). If you need a
checkout, run `git clone https://github.com/stepport/stepport-go.git` and
`cd stepport-go`. The [HTTP example](../../examples/http) needs no external services.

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
## Install a specific revision

Start in a checkout of the published Git commit you want to test. The following
commands copy just the example into a new directory and install that commit
as a module dependency. Go may record a pseudo-version in `go.mod`.

```sh
revision=$(git rev-parse HEAD)
consumer=$(mktemp -d)
git archive "${revision}:examples/http" | tar -xf - -C "$consumer"
cd "$consumer"
export GOWORK=off
unset EXAMPLE_URL STEPPORT_HTTPCLIENT__BASEURL
go mod init example.test/health
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
go list -m github.com/stepport/stepport-go github.com/cucumber/godog
go test -count=1 -v ./...
```

Expect `TestStandalone` and `TestExistingGodog` to pass. Keep one approach in
your project. In [health_test.go](../../examples/http/health_test.go), the
standalone test calls `suite.Run(t)`. The other test registers StepPort in
the Godog scenario initializer. You can keep [existing steps](core.md#existing)
there. Neither approach imports the acceptance suite.

In an existing module, copy the feature, fixture, configuration and the test
you chose into one test package. Keep the directory layout. Use the same
`go get` command with the full commit SHA, then run `go mod tidy` and check
the selected versions of StepPort and Godog. Skip `go mod init`.

<a id="service"></a>
## Point the test at your service

Use a running test service with the same health contract. To try the
[Playground](https://github.com/stepport/stepport-playground/blob/3ee229c63bd27c3c7e0066c0e28000aac178fbc0/docs/en/index.md#run), start its Compose stack in a separate terminal and
leave it running. The disposable payment runner uses temporary ports and
shuts down after the tests. From the consumer module, run the following
command with the base URL, omitting `/health`.

```sh
EXAMPLE_URL=http://127.0.0.1:9090 go test -count=1 -v -run '^TestStandalone$' ./...
```

If you started the Playground, stop your stack with `docker compose down`
in its directory after the test.

A configured URL disables the temporary server. A connection failure, wrong
status or different body fails the test. Use `-count=1` to avoid cached results.
For a payment with external dependencies see [HTTP mocks](http-mock.md).

<a id="candidate"></a>
## HTTP MVP candidate

This first candidate targets Go 1.26 and Godog v0.16.0. It combines the
[step catalogue](../../spec/steps.json), YAML configuration,
[fixtures and templates](resources.md), shared [assertions](assertions.md), the
[HTTP client](http-client.md) and WireMock. Run scenarios sequentially.
Selectors implement the [documented subsets](assertions.md#selectors). Use dedicated
WireMock journals for [bounded observations](http-mock.md#waiting).

Before v1.0.0, review [compatibility](index.md#compatibility) on each upgrade.
The payment suite tests [Playground 3ee229c](https://github.com/stepport/stepport-playground/tree/3ee229c63bd27c3c7e0066c0e28000aac178fbc0)
with WireMock 3.13.2-3. The Playground is versioned independently.
See its [image checks](https://github.com/stepport/stepport-playground/blob/3ee229c63bd27c3c7e0066c0e28000aac178fbc0/docs/en/release.md#build)
and [rollback procedure](https://github.com/stepport/stepport-playground/blob/3ee229c63bd27c3c7e0066c0e28000aac178fbc0/docs/en/release.md#rollback).
