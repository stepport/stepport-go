# StepPort Go

StepPort Go runs Gherkin component tests with Godog.
[StepPort Go v0.4.0](docs/en/release-notes.md) adds a read-only
[Redis assertion](docs/en/redis.md) for Go suites. Use it to check that
replaying a payment preserves the payment ID and the original key expiry.

## Install v0.4.0 without Docker

Start in a full clone of this repository with Git, tar, the latest Go 1.26
patch and no `STEPPORT_` overrides. This example installs the CLI and library
at the [v0.4.0 tag](https://github.com/stepport/stepport-go/releases/tag/v0.4.0).
If your clone predates the release, run `git fetch origin tag v0.4.0` first.

```sh
revision=v0.4.0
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
[payments](docs/en/payments.md) for a WireMock example. The CLI keeps its
30 built-in steps. Go suites can register the [PostgreSQL](docs/en/postgresql.md#read)
and [Redis](docs/en/redis.md#register) assertions separately.
See [how to return to v0.3.0](docs/en/release-notes.md#rollback).

[English](docs/en/index.md) · [Português brasileiro](docs/pt-BR/index.md) · [Contributing](CONTRIBUTING.md) · [Apache 2.0](LICENSE)
