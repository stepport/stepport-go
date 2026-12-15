<a id="overview"></a>
# StepPort Go v0.3.0 release notes (draft)

The candidate adds an optional read-only PostgreSQL assertion for Go
suites. Use the [tested commit](getting-started.md#consumer) to try it
before tagging. [v0.2.0](https://github.com/stepport/stepport-go/releases/tag/v0.2.0)
remains the published version. Follow [#54](https://github.com/stepport/stepport-go/issues/54)
for the verification results.

<a id="changes"></a>
## What changed since v0.2.0

- [Register a named query](postgresql.md#read) in Go with fixed SQL, bound
  parameters and a reader account. The step expects exactly one row with
  non-null `UUID`, `BigInt` or `Text` values. Features and fixtures contain
  neither SQL nor credentials.
- Each assertion opens a fresh read-only transaction. One second covers
  connection, execution and reading. There are no retries. [Diagnostics](postgresql.md#verification)
  distinguish missing, duplicate and mismatched rows without exposing their contents.
- [P30](postgresql.md#run) checks the stored payment after creation and
  again after replay. Both reads must find the same single payment. The
  bank mock must receive one authorisation request. The Playground keeps
  [idempotency keys](postgresql.md#storage) in memory for one running instance.

<a id="compatibility"></a>
## Upgrade from v0.2.0

[Install the CLI and library together](getting-started.md#consumer) with
the latest Go 1.26 patch. Existing HTTP suites need no changes. The Go API
remains compatible, and Godog v0.16.0, YAML settings, fixture formats and
matching rules are unchanged.

The module now requires pgx v5.13.0. The CLI and HTTP example do not link
the driver. The CLI keeps its [30 built-in steps](../../spec/steps.json).
Only Go suites that register `postgresql.New` can use the
[PostgreSQL step](../../spec/postgresql.json).

The [HTTP suite](payments.md#run) and P30 pin
[Playground d50e40c](https://github.com/stepport/stepport-playground/tree/d50e40c37285208368d3e02e2920abae710ee002) and WireMock 3.13.2-3.
Only P30 starts PostgreSQL 17.12. The Playground has its own release cycle.

<a id="rollback"></a>
## Return to v0.2.0

Restore your v0.2.0 tests, features, `go.mod`, `go.sum` and CI configuration.
Remove any new PostgreSQL imports and registrations. In a fresh
[quickstart](getting-started.md#consumer) directory, use these commands
to select v0.2.0 for the library and CLI and rerun the tests.

```sh
go get github.com/stepport/stepport-go@v0.2.0
go mod tidy
GOBIN="$PWD/bin" go install github.com/stepport/stepport-go/cmd/stepport@v0.2.0
go test -count=1 ./...
```

You can keep the existing CLI snippets. Rolling back the client leaves
data in external services intact.
