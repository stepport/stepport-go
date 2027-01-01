# StepPort Go

StepPort Go runs Gherkin component tests with Godog.
With the [v0.9.0 candidate](docs/en/release-notes.md), submit a report
over HTTP and check the resulting object through the S3 API. Compare its
contents and metadata, then use a verified field in a follow-up request.
The five new steps are read-only and opt-in. The 99 built-ins, 12 storage
forms and five RabbitMQ forms remain available.

[Try the HTTP lesson](docs/en/learn-http.md) · [Faça o exercício de HTTP](docs/pt-BR/learn-http.md)

[Find a step by task](docs/en/steps.md) · [Escolha um step por tarefa](docs/pt-BR/steps.md)

[Try storage checks](docs/en/persistence-adoption.md) · [Experimente as verificações de persistência](docs/pt-BR/persistence-adoption.md)

[Try RabbitMQ](docs/en/rabbitmq-adoption.md) · [Experimente o RabbitMQ](docs/pt-BR/rabbitmq-adoption.md)

[Check an S3 report](docs/en/s3.md) · [Verifique um relatório no S3](docs/pt-BR/s3.md)

## Try the v0.9.0 candidate without Docker

In a full clone with Go 1.26.12 or a newer 1.26 patch, leave `EXAMPLE_URL` and
`STEPPORT_` overrides unset. Run `go test -count=1 -v ./examples/http` to try
both Go integrations against temporary local servers.

To install in a clean module, follow the [PowerShell guide](docs/en/getting-started.md#consumer)
or use the POSIX commands below with Git and tar.
Use the [integrated S3 commit](https://github.com/stepport/stepport-go/commit/46e9572e95995bff199ea9927f08d24c8ee2035e)
for the example, CLI, library and optional extensions while v0.9.0 is under
review. If your clone lacks this commit, run `git fetch origin main`.
For the stable release, use the [v0.8.0 guide](https://github.com/stepport/stepport-go/blob/8250509cde2ac3fd6174063f63dd406016671eb8/docs/en/getting-started.md#consumer)
with `revision=v0.8.0`. That version predates S3.

```sh
repo=$PWD
revision=46e9572e95995bff199ea9927f08d24c8ee2035e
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

## Check a report through the S3 API

Explore the [five S3 steps](docs/en/steps.md#objects) in the same module.
These commands work without Docker, an AWS account or credentials.

```sh
"$consumer/bin/stepport" steps --catalogue s3 --family objects
"$consumer/bin/stepport" steps --catalogue s3 --id s3.waitMatch
"$consumer/bin/stepport" snippets --guided --catalogue s3 > "$consumer/s3.code-snippets"
```

[Check all 30 optional scenarios offline](docs/en/release-notes.md#preview).
To run S3 steps, [register a reader in Go](docs/en/s3.md#bindings) and
bind one key to the HTTP submission ID. Only confirmed absence allows a
retry. Access denied leaves the object's presence unknown. Try the
[inventory export](docs/en/s3-adoption.md) with a local store.
[Live AWS validation is pending](docs/en/s3-aws.md).

## Explore RabbitMQ

Try the five [messaging steps](docs/en/steps.md#messaging)
from the same temporary module. These commands need no broker or credentials.

```sh
"$consumer/bin/stepport" steps --catalogue rabbitmq --family messaging
"$consumer/bin/stepport" steps --catalogue rabbitmq --id rabbitmq.send
"$consumer/bin/stepport" snippets --guided --catalogue rabbitmq > "$consumer/rabbitmq.code-snippets"
```

To execute these steps, [register the extension in a Go suite](docs/en/rabbitmq.md#registration).
Start a read-only observer before triggering the action. Register a
[publisher](docs/en/rabbitmq.md#send) to send a command. Check the consumer
effect independently of the publisher confirmation. `stepport run` stays HTTP-only.

## Check Redis and PostgreSQL

The CLI supports all 12 storage forms offline. Two cover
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
[rollback to v0.8.0](docs/en/release-notes.md#rollback).

[English](docs/en/index.md) · [Português brasileiro](docs/pt-BR/index.md) · [Contributing](CONTRIBUTING.md) · [Apache 2.0](LICENSE)
