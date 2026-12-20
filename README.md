# StepPort Go

StepPort Go runs Gherkin component tests with Godog. The
[v0.5.0 candidate](docs/en/release-notes.md) adds 63 HTTP steps. Check
which calls reached a provider, when the first body byte arrived or
whether two simultaneous payment requests triggered just one call to the
[bank authorisation mock](acceptance/features/concurrency.feature).

## Try the candidate without Docker

Start in a full clone with Git, tar, the latest Go 1.26 patch and no
`STEPPORT_` overrides. The commands use the [same commit](https://github.com/stepport/stepport-go/commit/3e3318070b2ef6448b3e03dd85fe6321c6cb75df)
for the examples, CLI and library. To try the [published v0.4.0](https://github.com/stepport/stepport-go/releases/tag/v0.4.0)
instead, set `revision=v0.4.0` on the first line. Fetch the tag first
with `git fetch origin tag v0.4.0` if your clone lacks it.

```sh
revision=3e3318070b2ef6448b3e03dd85fe6321c6cb75df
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

## Explore the 93 built-in steps

With the candidate CLI installed, [check one scenario from each phase](docs/en/release-notes.md#preview)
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
