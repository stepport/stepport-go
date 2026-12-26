# StepPort Go

StepPort Go runs Gherkin component tests with Godog.
The [v0.8.0 candidate](docs/en/release-notes.md) adds five optional
RabbitMQ steps. Observe an event, check for duplicates over a fixed window
and reuse a verified field. Send a command and check its effect separately.
The 99 built-in steps and 12 optional storage forms remain available.

[Try the HTTP lesson](docs/en/learn-http.md) · [Faça o exercício de HTTP](docs/pt-BR/learn-http.md)

[Find a step by task](docs/en/steps.md) · [Escolha um step por tarefa](docs/pt-BR/steps.md)

[Try storage checks](docs/en/persistence-adoption.md) · [Experimente as verificações de persistência](docs/pt-BR/persistence-adoption.md)

[Try RabbitMQ](docs/en/rabbitmq-adoption.md) · [Experimente o RabbitMQ](docs/pt-BR/rabbitmq-adoption.md)

## Try the v0.8.0 candidate without Docker

In a full clone with Go 1.26.12 or a newer 1.26 patch, leave `EXAMPLE_URL` and
`STEPPORT_` overrides unset. Run `go test -count=1 -v ./examples/http` to try
both Go integrations against temporary local servers.

To install in a clean module, follow the [PowerShell guide](docs/en/getting-started.md#consumer)
or use the POSIX commands below with Git and tar.
Use [commit a426e6f](https://github.com/stepport/stepport-go/commit/a426e6f0570206160c17eca472c60d5e7cfd695a)
for the example, CLI, library and optional extensions. To stay on the published
[v0.7.0](https://github.com/stepport/stepport-go/releases/tag/v0.7.0), set `revision=v0.7.0`
and skip the RabbitMQ commands. If you need the tag, run
`git fetch origin tag v0.7.0` first.

```sh
repo=$PWD
revision=a426e6f0570206160c17eca472c60d5e7cfd695a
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

## Explore RabbitMQ

With the candidate CLI installed, try the five [messaging steps](docs/en/steps.md#messaging)
from the same temporary module. These commands need no broker or credentials.

```sh
"$consumer/bin/stepport" steps --catalogue rabbitmq --family messaging
"$consumer/bin/stepport" steps --catalogue rabbitmq --id rabbitmq.send
"$consumer/bin/stepport" snippets --guided --catalogue rabbitmq > "$consumer/rabbitmq.code-snippets"
```

[Check 13 RabbitMQ and ten storage scenarios offline](docs/en/release-notes.md#preview).
To execute them, [register the extension in a Go suite](docs/en/rabbitmq.md#registration).
Start a read-only observer before triggering the action. Register a
[publisher](docs/en/rabbitmq.md#send) to send a command. Check the consumer
effect independently of the publisher confirmation. `stepport run` stays HTTP-only.

## Check Redis and PostgreSQL

Both CLI versions support all 12 storage forms offline. Two cover
the original payment replay checks. The other ten cover named records,
complete query results, bounded waits and captures.

```sh
"$consumer/bin/stepport" steps --catalogue redis --id redis.waitMatch
"$consumer/bin/stepport" steps --catalogue postgresql --id postgresql.rows
"$consumer/bin/stepport" snippets --catalogue redis,postgresql --guided > "$consumer/storage.code-snippets"
```

The [offline check](docs/en/check.md#storage) reports which steps need a
live reader. Execute storage steps in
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
[rollback to v0.7.0](docs/en/release-notes.md#rollback).

[English](docs/en/index.md) · [Português brasileiro](docs/pt-BR/index.md) · [Contributing](CONTRIBUTING.md) · [Apache 2.0](LICENSE)
