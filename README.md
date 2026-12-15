# StepPort Go

StepPort Go runs Gherkin component tests with Godog. The
[v0.3.0 candidate](docs/en/release-notes.md) adds a read-only
[PostgreSQL assertion](docs/en/postgresql.md) for Go suites. Use it to
check that replaying a payment leaves one stored row.

## Try the candidate without Docker

Use Git, tar and the latest Go 1.26 patch. Start in a full clone of this
repository with no `STEPPORT_` overrides. The commands install the CLI and
library at the same commit and run an HTTP example. To stay on the
[published version](https://github.com/stepport/stepport-go/releases/tag/v0.2.0),
use `revision=v0.2.0` instead.

```sh
revision=2534ba1bc14812ec8542387d50f9f27db1fa1f17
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
30 built-in steps. Only Go suites that register the extension can use
the PostgreSQL step. See [how to return to v0.2.0](docs/en/release-notes.md#rollback).

[English](docs/en/index.md) · [Português brasileiro](docs/pt-BR/index.md) · [Contributing](CONTRIBUTING.md) · [Apache 2.0](LICENSE)
