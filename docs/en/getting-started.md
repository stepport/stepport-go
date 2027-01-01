<a id="overview"></a>
# Your first HTTP scenario

Use Git and the latest Go 1.26 patch (at least 1.26.12). If you need a
checkout, run `git clone https://github.com/stepport/stepport-go.git` and
`cd stepport-go`. The [HTTP example](../../examples/http) needs no Docker
or external services. Go may download dependencies on the first run.
Start in a fresh terminal without `STEPPORT_` overrides. Follow the blocks
for your shell and stop if a command fails.

**POSIX shell**

```sh
unset EXAMPLE_URL STEPPORT_HTTPCLIENT__BASEURL
go test -count=1 -v ./examples/http
```

**PowerShell 7 on Windows**

```powershell
$env:EXAMPLE_URL = $null
$env:STEPPORT_HTTPCLIENT__BASEURL = $null
go test -count=1 -v ./examples/http
```

Expect both `TestStandalone` and `TestExistingGodog` to pass. Each runs the
same scenario against its own temporary HTTP server.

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
`{"status":"UP"}`. To use this example in a new project, install the CLI and
library below. The CLI needs a running service only for [execution](#service).

<a id="consumer"></a>
## Install the CLI and library

Use the [integrated S3 commit](https://github.com/stepport/stepport-go/commit/46e9572e95995bff199ea9927f08d24c8ee2035e)
for the example, CLI, library and optional extensions while v0.9.0 is under
review. If your clone lacks this commit, run `git fetch origin main`.
For the stable release, use the [v0.8.0 guide](https://github.com/stepport/stepport-go/blob/8250509cde2ac3fd6174063f63dd406016671eb8/docs/en/getting-started.md#consumer)
with `revision=v0.8.0`. That version predates S3.

Start at the root of a full clone. Stay in the same terminal to keep the
repository path (`repo`), version (`revision`), temporary module directory
(`consumer`) and CLI path (`stepport`). The example disables Go workspaces
in this terminal and uses a new module without a local `replace`.

**POSIX shell with tar**

```sh
repo=$PWD
revision=46e9572e95995bff199ea9927f08d24c8ee2035e
consumer=$(mktemp -d)
stepport="$consumer/bin/stepport"
git archive "${revision}:examples/http" | tar -xf - -C "$consumer"
cd "$consumer"
export GOWORK=off
unset EXAMPLE_URL STEPPORT_HTTPCLIENT__BASEURL
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$stepport"
go mod init example.test/health
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
go list -m github.com/stepport/stepport-go github.com/cucumber/godog
go test -count=1 -v ./...
```

**PowerShell 7 on Windows**

```powershell
$repo = $PWD.Path
$revision = '46e9572e95995bff199ea9927f08d24c8ee2035e'
$consumer = Join-Path ([IO.Path]::GetTempPath()) "stepport-$([guid]::NewGuid())"
$stepport = Join-Path $consumer 'bin/stepport.exe'
git archive --format=zip --output "$consumer.zip" "${revision}:examples/http"
Expand-Archive -LiteralPath "$consumer.zip" -DestinationPath $consumer
Set-Location -LiteralPath $consumer
$env:GOWORK = 'off'
$env:EXAMPLE_URL = $null
$env:STEPPORT_HTTPCLIENT__BASEURL = $null
$previousBin = $env:GOBIN
try {
    $env:GOBIN = Join-Path $consumer 'bin'
    go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
} finally {
    $env:GOBIN = $previousBin
}
go version -m $stepport
go mod init example.test/health
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
go list -m github.com/stepport/stepport-go github.com/cucumber/godog
go test -count=1 -v ./...
```

Compare the StepPort version in the binary's `mod` line with `go list -m`.
Both should show the same Go pseudo-version ending in `-46e9572e9599`.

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

**POSIX shell**

```sh
EXAMPLE_URL=http://127.0.0.1:9090 "$stepport" check
mkdir .vscode && "$stepport" snippets > .vscode/stepport.code-snippets
```

**PowerShell 7 on Windows**

```powershell
try {
    $env:EXAMPLE_URL = 'http://127.0.0.1:9090'
    & $stepport check
} finally {
    $env:EXAMPLE_URL = $null
}
if (New-Item -ItemType Directory -Path .vscode -ErrorAction Stop) {
    & $stepport snippets | Set-Content -Encoding utf8NoBOM .vscode/stepport.code-snippets
}
```

Expect `Checked 1 scenario, 3 steps.` and a [VS Code JSON file](snippets.md)
in the new module's `.vscode/` directory. In an existing workspace, review
any file with the same name before replacing it.
Neither command sends requests. The default [HTTP check](check.md#limits)
skips fixture contents. Use `check --strict` to inspect HTTP fixtures.
Selected [storage](check.md#storage) and [RabbitMQ](check.md#messaging)
steps check their fixtures in both modes. So do [S3 comparisons](check.md#objects).
They validate the descriptor and its local files. Only the registered Go
suite reads the actual object.

<a id="service"></a>
## Run against a test service

Use a running test service with the same health contract. To try the
[Playground](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/en/index.md#run), start its Compose stack in a separate terminal and
leave it running. The disposable payment runner uses temporary ports and
shuts down after the tests. From the consumer module, use the base URL
without `/health`. The CLI and Go test each send one request.

**POSIX shell**

```sh
export EXAMPLE_URL=http://127.0.0.1:9090
"$stepport" run
go test -count=1 -v -run '^TestStandalone$' ./...
unset EXAMPLE_URL
```

**PowerShell 7 on Windows**

```powershell
try {
    $env:EXAMPLE_URL = 'http://127.0.0.1:9090'
    & $stepport run
    go test -count=1 -v -run '^TestStandalone$' ./...
} finally {
    $env:EXAMPLE_URL = $null
}
```

If you started the Playground, stop your stack with `docker compose down`
in its directory after the test.

Expect `Passed 1 scenario, 3 steps.` and a passing Go test. The CLI exits
0 for success or help, 1 for an empty selection or a failure during
validation, execution, cleanup or output, and 2 for invalid usage.
For [JUnit XML](run.md#junit),
use `run --format junit` in place of `run` and preserve the exit status.
Keep secrets out of paths and configuration keys visible in diagnostics.
Next, [create and retrieve a payment](learn-http.md#payment) using
[HTTP mocks](http-mock.md) for external dependencies.

<a id="candidate"></a>
## Compatibility and rollback

The v0.9.0 candidate keeps all 99 built-ins, 12 storage forms and five
RabbitMQ forms. The CLI and HTTP example do not link the AWS SDK.
Use `--catalogue` with `steps`, `snippets` and `check` for offline authoring.
The `run` command executes built-ins only.

List the five S3 steps and export [guided snippets](snippets.md#objects)
for all four extensions. These commands need no services or credentials.

**POSIX shell**

```sh
"$stepport" steps --catalogue s3 --family objects
"$stepport" snippets --guided --catalogue s3,rabbitmq,redis,postgresql > "$consumer/all.code-snippets"
```

**PowerShell 7 on Windows**

```powershell
& $stepport steps --catalogue s3 --family objects
& $stepport snippets --guided --catalogue 's3,rabbitmq,redis,postgresql' |
    Set-Content -LiteralPath (Join-Path $consumer 'all.code-snippets') -Encoding utf8NoBOM
```

Expect five entries under `objects` and 123 snippets in `all.code-snippets`,
including the built-ins and two starters. Then [check all 30 optional
scenarios offline](release-notes.md#preview).

To execute optional steps, install [S3](s3.md#bindings), [RabbitMQ](rabbitmq.md#registration),
[PostgreSQL](postgresql.md#read) or [Redis](redis.md#register) at the library
revision and register the extension in a [Go suite](core.md#existing).
Review the [upgrade guide](release-notes.md#compatibility) and keep the
[v0.8.0 rollback commands](release-notes.md#rollback) with your CI configuration.

This checkout tests [Playground b55818b](https://github.com/stepport/stepport-playground/tree/b55818ba2bd4fd8704023e6671e9e5bac90f88ea)
with WireMock 3.13.2-3. The Playground is versioned independently.
See its [image checks](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/en/release.md#build)
and [rollback procedure](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/en/release.md#rollback).
