# StepPort Go

StepPort Go runs Gherkin component tests with Godog.
[StepPort Go v0.7.0](docs/en/release-notes.md) adds ten optional steps
for Redis and PostgreSQL. Check what a service stored, wait for a change
and use a verified field in the next HTTP request. The 99 built-in steps
still work without a storage driver.

[Try the HTTP lesson](docs/en/learn-http.md) · [Faça o exercício de HTTP](docs/pt-BR/learn-http.md)

[Find a step by task](docs/en/steps.md) · [Escolha um step por tarefa](docs/pt-BR/steps.md)

[Try storage checks](docs/en/persistence-adoption.md) · [Experimente as verificações de persistência](docs/pt-BR/persistence-adoption.md)

[Try RabbitMQ](docs/en/rabbitmq-adoption.md) · [Experimente o RabbitMQ](docs/pt-BR/rabbitmq-adoption.md)

## Try v0.7.0 without Docker

In a full clone with Go 1.26.12 or a newer 1.26 patch, leave `EXAMPLE_URL` and
`STEPPORT_` overrides unset. Run `go test -count=1 -v ./examples/http` to try
both Go integrations against temporary local servers.

To install in a clean module, follow the [PowerShell guide](docs/en/getting-started.md#consumer)
or use the POSIX commands below with Git and tar.
Use the [v0.7.0 tag](https://github.com/stepport/stepport-go/releases/tag/v0.7.0) for
the example, CLI and library. If your clone lacks the tag, run
`git fetch origin tag v0.7.0` first.

```sh
revision=v0.7.0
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

After installation, try these commands in the same module.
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

## Explore RabbitMQ on this branch

From the repository root, use the CLI in this checkout. The v0.7.0 tag
predates the five [RabbitMQ forms](docs/en/steps.md#messaging).

```sh
go run ./cmd/stepport steps --catalogue rabbitmq --family messaging
go run ./cmd/stepport steps --catalogue rabbitmq --id rabbitmq.send
go run ./cmd/stepport snippets --guided --catalogue rabbitmq
```

[Check all 13 payment scenarios offline](docs/en/check.md#messaging)
without a broker or credentials. For execution, [register a Go suite](docs/en/rabbitmq-adoption.md).
Start a [read-only observer](docs/en/rabbitmq.md) before the action, count deliveries
and save a verified field. Register a publisher to send a command. Verify
the consumer effect separately. `stepport run` stays HTTP-only.

## Check Redis and PostgreSQL

With the v0.7.0 CLI, explore all 12 storage forms offline. Two cover
the original payment replay checks. The other ten cover named records,
complete query results, bounded waits and captures.

```sh
"$consumer/bin/stepport" steps --catalogue redis --id redis.waitMatch
"$consumer/bin/stepport" steps --catalogue postgresql --id postgresql.rows
"$consumer/bin/stepport" snippets --catalogue redis,postgresql --guided > "$consumer/storage.code-snippets"
```

[Check ten scenarios without services](docs/en/release-notes.md#preview).
The CLI reports which checks need a live reader. Execute storage steps in
a Go suite with [Redis](docs/en/redis.md#records) or
[PostgreSQL](docs/en/postgresql.md#rows) registered.

## Explore the 99 built-in steps

[Count zero, one or many calls](docs/en/http-observations.md#counts),
[check a response by name](docs/en/http-client.md#selection),
[capture a download header](docs/en/http-captures.md#headers) or
[inspect the same SSE event more than once](docs/en/http-streams.md#current).

[Compare ways to write the same test](docs/en/http-decisions.md).

- Inspect [mock traffic, retries and call order](docs/en/http-observations.md).
- Measure [body bytes and response times](docs/en/http-measurements.md).
- Exercise [transport failures](docs/en/http-resilience.md) and [payload limits](docs/en/http-boundaries.md).
- Read [streams](docs/en/http-streams.md), verify [downloads](docs/en/http-downloads.md)
  and inspect [form uploads](docs/en/http-forms.md).
- Check [headers, cookies and response contracts](docs/en/http-semantics.md),
  follow [pages](docs/en/http-pages.md), [poll reports](docs/en/http-reports.md)
  and send [concurrent requests](docs/en/http-concurrency.md).

See the [upgrade guide](docs/en/release-notes.md#compatibility) and
[rollback to v0.6.0](docs/en/release-notes.md#rollback).

[English](docs/en/index.md) · [Português brasileiro](docs/pt-BR/index.md) · [Contributing](CONTRIBUTING.md) · [Apache 2.0](LICENSE)
