# StepPort Go

StepPort Go runs Gherkin component tests with Godog. The
[v0.6.0 candidate](docs/en/release-notes.md) helps you find a step, check
your feature offline and diagnose a failure on the first run. It adds
six HTTP steps and keeps the 93 from v0.5.0.

[Try the HTTP lesson](docs/en/learn-http.md) · [Faça o exercício de HTTP](docs/pt-BR/learn-http.md)

[Find an HTTP step by task](docs/en/steps.md) · [Escolha um step HTTP por tarefa](docs/pt-BR/steps.md)

## Try the candidate without Docker

In a full clone with Go 1.26.12 or a newer 1.26 patch, leave `EXAMPLE_URL` and
`STEPPORT_` overrides unset. Run `go test -count=1 -v ./examples/http` to try
both Go integrations against temporary local servers.

To install in a clean module, follow the [PowerShell guide](docs/en/getting-started.md#consumer)
or use the POSIX commands below with Git and tar.
The example, CLI and library use [the same commit](https://github.com/stepport/stepport-go/commit/8b129920d33cbb2779e2200e21c46202f313fadb).
For the [published version](https://github.com/stepport/stepport-go/releases/tag/v0.5.0),
set `revision=v0.5.0` on the first line. Fetch the tag with
`git fetch origin tag v0.5.0` if your clone lacks it.

```sh
revision=8b129920d33cbb2779e2200e21c46202f313fadb
consumer=$(mktemp -d)
git archive "${revision}:examples/http" | tar -xf - -C "$consumer"
cd "$consumer"
export GOWORK=off
unset EXAMPLE_URL STEPPORT_HTTPCLIENT__BASEURL
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go mod init example.test/health
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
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

## Find a step and check a feature

With the candidate installed, try these commands in the same module.
They run without a service.

```sh
"$consumer/bin/stepport" steps retry
"$consumer/bin/stepport" steps --id httpmock.countExact
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check --strict
```

Use [guided VS Code snippets](docs/en/snippets.md) to start a scenario.
[Strict checks](docs/en/check.md#strict) catch missing fixtures before a
request. Add [`--details`](docs/en/run.md#details) to the first `run`
to get a JSON diagnostic without repeating a payment.

## Explore the 99 built-in steps

[Count zero, one or many calls](docs/en/http-observations.md#counts),
[check a response by name](docs/en/http-client.md#selection),
[capture a download header](docs/en/http-captures.md#headers) or
[inspect the same SSE event more than once](docs/en/http-streams.md#current).

[Check all six additions in five scenarios](docs/en/release-notes.md#preview)
or [compare ways to write the same test](docs/en/http-decisions.md).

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
and [rollback to v0.5.0](docs/en/release-notes.md#rollback).

[English](docs/en/index.md) · [Português brasileiro](docs/pt-BR/index.md) · [Contributing](CONTRIBUTING.md) · [Apache 2.0](LICENSE)
