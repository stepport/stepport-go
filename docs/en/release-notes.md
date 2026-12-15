<a id="overview"></a>
# StepPort Go v0.4.0 release notes

[StepPort Go v0.4.0](https://github.com/stepport/stepport-go/releases/tag/v0.4.0)
adds a read-only Redis assertion for Go suites.
[Install the CLI and library](getting-started.md#consumer) with `revision=v0.4.0`.
See [#62](https://github.com/stepport/stepport-go/issues/62) for the release checks.

<a id="changes"></a>
## What changed since v0.3.0

- [Register `redis.New`](redis.md#register) with a scoped reader account on
  an isolated Redis 7 or newer primary. Use a trusted test network because
  the connection uses no TLS. Keep credentials out of features and fixtures.
- The [new step](../../spec/redis.json) checks the payment ID and the
  original 60-second expiry. It compares absolute deadlines using Redis time.
  Each read has a one-second budget, honours earlier caller deadlines and
  runs once. [Diagnostics](redis.md#read) omit keys, values and credentials.
- [P31](redis.md#run) sends the same payment twice and checks both HTTP
  responses, the Redis entry after each request and one bank call. The
  [Playground](redis.md#lifecycle) keeps the reservation in memory even
  after the entry expires. A restart or a different instance can allow
  another charge.

<a id="compatibility"></a>
## Upgrade from v0.3.0

Use the latest Go 1.26 patch. Existing HTTP and PostgreSQL suites need no
changes. The existing Go API, Godog v0.16.0, YAML settings, fixture formats
and matching rules remain compatible.

The module adds Redigo v1.9.3 for the optional Redis reader. The CLI and
HTTP example link neither storage driver. The CLI keeps its
[30 built-in steps](../../spec/steps.json). Each storage step requires
explicit registration in Go.

The payment suites pin [Playground 4996047](https://github.com/stepport/stepport-playground/tree/49960471c1823abc3d259c123b8510d42845a622)
and WireMock 3.13.2-3. Run the [HTTP suite](payments.md#run) without a
database, [P30](postgresql.md#run) with PostgreSQL 17.12 and P31 with
Redis 7.4.12 in separate stacks.

<a id="rollback"></a>
## Return to v0.3.0

Remove Redis imports, registrations and steps. Restore your v0.3.0 tests,
module files and CI settings. In the [quickstart module](getting-started.md#consumer),
select the previous version and rerun the HTTP tests.

```sh
revision=v0.3.0
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
GOBIN="$PWD/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$PWD/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
```

The binary's `mod` line and `go list -m` should both show `v0.3.0`.
Rolling back the client leaves data in external services intact.
