# StepPort Go

StepPort Go runs Gherkin component tests with Godog.
The [v0.4.0 candidate](docs/en/release-notes.md) adds a read-only
[Redis assertion](docs/en/redis.md) for Go suites. Use it to check that
replaying a payment preserves the payment ID and the original key expiry.

## Try the candidate without Docker

Start in a full clone of this repository with Git, tar, the latest Go 1.26
patch and no `STEPPORT_` overrides. This example installs the CLI and library
at the same commit. To use the [published v0.3.0](https://github.com/stepport/stepport-go/releases/tag/v0.3.0)
for the HTTP example, set `revision=v0.3.0` in the first line.

```sh
revision=860eb27d08a4df6ab7fd5d1a4670a44168af1691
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
[payments](docs/en/payments.md) for a WireMock example. The CLI at the revision
above has 30 built-in steps. This checkout adds 18 [HTTP mock observations](docs/en/http-observations.md),
12 [HTTP measurements](docs/en/http-measurements.md) and four [transport failure steps](docs/en/http-resilience.md).
The 93 built-in steps now include eight for [live streams](docs/en/http-streams.md),
seven for [binary downloads](docs/en/http-downloads.md) and three for
[forms and captured parts](docs/en/http-forms.md).
Check [headers, cookies and response contracts](docs/en/http-semantics.md),
follow [cursor pages](docs/en/http-pages.md), [poll a 202 response](docs/en/http-reports.md)
and [run overlapping requests](docs/en/http-concurrency.md).
See the [payment size limits](docs/en/http-boundaries.md) for byte-exact cases.
Go suites can register the [PostgreSQL](docs/en/postgresql.md#read)
and [Redis](docs/en/redis.md#register) assertions separately.
See [how to return to v0.3.0](docs/en/release-notes.md#rollback).

[English](docs/en/index.md) · [Português brasileiro](docs/pt-BR/index.md) · [Contributing](CONTRIBUTING.md) · [Apache 2.0](LICENSE)
