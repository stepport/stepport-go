# StepPort Go

StepPort Go runs Gherkin component tests with Godog.
[StepPort Go v0.5.0](docs/en/release-notes.md) adds 63 HTTP steps. Check
which calls reached a provider, when the first body byte arrived or
whether two simultaneous payment requests triggered just one call to the
[bank authorisation mock](acceptance/features/concurrency.feature).

[Try the HTTP lesson](docs/en/learn-http.md) · [Faça o exercício de HTTP](docs/pt-BR/learn-http.md)

[Find an HTTP step by task](docs/en/steps.md) · [Escolha um step HTTP por tarefa](docs/pt-BR/steps.md)

With a [CLI built from this checkout](docs/en/steps.md#cli), try
`stepport steps retry`, [guided VS Code snippets](docs/en/snippets.md),
[offline reference checks](docs/en/check.md#strict) and
[JSON failure details](docs/en/run.md#details). These commands and options
are newer than the v0.5.0 example below.

## Try v0.5.0 without Docker

In a full clone with Go 1.26.12 or a newer 1.26 patch, leave `EXAMPLE_URL` and
`STEPPORT_` overrides unset. Run `go test -count=1 -v ./examples/http` to try
both Go integrations against temporary local servers.

To install in a clean module, follow the [PowerShell guide](docs/en/getting-started.md#consumer)
or use the POSIX commands below with Git and tar.
Use the [published tag](https://github.com/stepport/stepport-go/releases/tag/v0.5.0)
for the example, CLI and library. If your clone lacks the tag, run
`git fetch origin tag v0.5.0` first.

```sh
revision=v0.5.0
consumer=$(mktemp -d)
git archive "${revision}:examples/http" | tar -xf - -C "$consumer"
cd "$consumer"
export GOWORK=off
unset EXAMPLE_URL STEPPORT_HTTPCLIENT__BASEURL
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go mod init example.test/health
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go test -count=1 -v ./...
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check
```

The Go tests start their own servers. The CLI checks all three steps
offline. A `STEPPORT_` override takes precedence over YAML, including
`${env.EXAMPLE_URL}`. Keep secrets out of file paths and configuration keys.
The CLI exits with 0 on success, 1 on failure or an empty selection, and
2 for invalid usage.

Follow the [quickstart](docs/en/getting-started.md#service) to run against
your service and [collect JUnit XML](docs/en/run.md#junit). Try
[payments](docs/en/payments.md) for a WireMock example.

## Explore the built-in steps

The current checkout has 99 built-in steps. The v0.5.0 release has 93.
With a local build, [count zero, one or many calls](docs/en/http-observations.md#counts),
[check a response by name](docs/en/http-client.md#selection),
[capture a download header](docs/en/http-captures.md#headers) or
[inspect the same SSE event more than once](docs/en/http-streams.md#current).

With the CLI installed, [check one scenario from each phase](docs/en/release-notes.md#preview)
without starting any services.

- Inspect [mock traffic, retries and call order](docs/en/http-observations.md).
- Measure [body bytes and response times](docs/en/http-measurements.md).
- Exercise [transport failures](docs/en/http-resilience.md) and [payload limits](docs/en/http-boundaries.md).
- Read [streams](docs/en/http-streams.md), verify [downloads](docs/en/http-downloads.md)
  and inspect [form uploads](docs/en/http-forms.md).
- Check [headers, cookies and response contracts](docs/en/http-semantics.md),
  follow [pages](docs/en/http-pages.md), [poll reports](docs/en/http-reports.md)
  and send [concurrent requests](docs/en/http-concurrency.md).

Go suites can also register [PostgreSQL](docs/en/postgresql.md#read) and
[Redis](docs/en/redis.md#register) assertions. See the [upgrade guide](docs/en/release-notes.md#compatibility)
and [rollback to v0.4.0](docs/en/release-notes.md#rollback).

[English](docs/en/index.md) · [Português brasileiro](docs/pt-BR/index.md) · [Contributing](CONTRIBUTING.md) · [Apache 2.0](LICENSE)
