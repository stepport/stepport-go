# StepPort Go

StepPort Go runs Gherkin component tests with Godog. The published **v0.1.0**
provides the Go library (`go get github.com/stepport/stepport-go@v0.1.0`).
The [v0.2.0 candidate](docs/en/release-notes.md) adds the CLI and keeps the
Go API and step definitions compatible. It has no release tag yet.

## Try the candidate without Docker

Use Git, tar and the latest Go 1.26 patch. From a full clone of this
repository, start with no `STEPPORT_` overrides. These commands install
both components at the same [tested commit](https://github.com/stepport/stepport-go/commit/cf60cba5bcbb4ca9b3ec7a3a4deb0022c46c0a98)
in a fresh module.

```sh
revision=cf60cba5bcbb4ca9b3ec7a3a4deb0022c46c0a98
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
[payments](docs/en/payments.md) for a WireMock example. To
[roll back](docs/en/getting-started.md#candidate), restore the previous
module files and CI configuration and remove the candidate CLI and snippets.

[English](docs/en/index.md) · [Português brasileiro](docs/pt-BR/index.md) · [Contributing](CONTRIBUTING.md) · [Apache 2.0](LICENSE)
