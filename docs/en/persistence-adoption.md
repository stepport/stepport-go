<a id="overview"></a>
# Add storage checks to an HTTP suite

Start with one question that the response alone cannot answer. Did the
cache keep the report as submitted? Does the database contain both
decisions after replay? Try the examples below in this checkout. The
[cycle review](https://github.com/stepport/stepport-go/issues/142) uses
reproducible tests. It includes no survey or user interview data.

<a id="prepare"></a>
## Choose what to enable

[StepPort Go v0.7.0](https://github.com/stepport/stepport-go/releases/tag/v0.7.0)
introduced the named readers and `--catalogue`. If you are upgrading from
v0.6.0, keep your features, module files, CLI and editor settings together
for [rollback](#rollback). The 99 built-ins work without either storage driver.

For the v0.8.0 candidate, use the same `revision` as the library in the
[quickstart module](getting-started.md#consumer). Install the CLI with
`go install "github.com/stepport/stepport-go/cmd/stepport@$revision"`.
When you choose a reader, use that same revision in the
[Redis](redis.md#register) or [PostgreSQL](postgresql.md#read) installation
commands. Check the module version with `go list -m github.com/stepport/stepport-go`.

| Task | Choose |
|---|---|
| Keep the original replay checks | [P30 and P31](persistence.md#compatibility) still use `postgresql.New` and `redis.New` with the original IDs and fixtures. |
| Check a named Redis string | Register [`redis.NewRecords`](redis.md#records). Include the old configuration in `Reader.Replay` if you also need P31. |
| Check a complete result | Register [`postgresql.NewResults`](postgresql.md#rows). Include the old queries in `Reader.Queries` if you also need P30. |

Register each extension once with `suite.Use` in a [standalone test](core.md#standalone)
or an [existing Godog suite](core.md#existing). The suite owns the names, key
scope, queries and credentials. Test authors choose a name and provide
the expected data. Use separate reader and fixture accounts.

From the repository root, use a POSIX shell without `STEPPORT_` overrides
and the latest Go 1.26 patch. Stay in the same shell for both examples.
Building may fetch Go modules. Browse the [steps](steps.md) and preview
[editor completions](snippets.md) offline. Enabling both catalogues adds
eight Redis and four PostgreSQL forms to the 99 built-ins.

```sh
bin=$(mktemp -d)
go build -o "$bin/stepport" ./cmd/stepport
"$bin/stepport" snippets --catalogue redis,postgresql --guided > "$bin/storage.code-snippets"
```

The loopback values below satisfy the example HTTP configurations.
Run each check from the directory containing its configuration so
`../fixtures` points to the shared files.
[Offline checks](check.md) send no requests. Expect one selected scenario
per command. Review each `deferred` location even when the command succeeds.
Go registration determines which names, bindings and types are valid.
Only execution tests access, actual content, deadlines and side effects.
Use the Go suite for storage steps. `stepport run` accepts built-in steps only.

The two storage runners require Git, Python 3.12 and Docker Compose v2.
Each builds [Playground 4b892b4](https://github.com/stepport/stepport-playground/commit/4b892b40162337d4649e880e1848f143f444e2dc)
in isolated projects. The [independent checks for #59](https://github.com/stepport/stepport-playground/issues/59)
merged in [059df07](https://github.com/stepport/stepport-playground/commit/059df078742cc2f49640ec37d2bfdfe51604e161)
without changing the service or Compose profiles.

<a id="redis"></a>
## Redis · Check the count at submission

```sh
"$bin/stepport" steps --catalogue redis --id redis.waitMatch
(
  cd acceptance/redis
  APP_URL=http://127.0.0.1:8080 CUSTOMER_URL=http://127.0.0.1:8081 \
  BANK_URL=http://127.0.0.1:8082 PLAYGROUND_TOKEN=offline \
  "$bin/stepport" check --catalogue redis --strict --tags @P84 features
)
```

In [P84](../../acceptance/redis/features/reports.feature) submit a report
with two payments. Add a third and release the report once. The
[fixture](../../acceptance/fixtures/redis/report.json) still expects two and
the ID from the submission. Wait for the cache to match, capture that ID
and retrieve the report over HTTP. [The reader](redis.md#wait) repeats
only reads and checks the original expiry.

```sh
python3 -B scripts/run_redis.py
```

Look for `TestRedisReports/P84` and `TestRedisReports/waitRecomputed`.
Both should pass. The [second test](../../acceptance/redis/reports_test.go)
places a count of three under a separate key. It requires the assertion to
time out with `last difference: mismatch`, leaving no captured ID. For this
failure in your project, compare the fixture with inputs at submission and
check when the worker counts payments. A longer wait cannot fix a stored
count calculated at release.

<a id="postgresql"></a>
## PostgreSQL · Detect a wrong decision with the right row count

```sh
"$bin/stepport" steps --catalogue postgresql --id postgresql.rows
(
  cd acceptance/postgresql
  APP_URL=http://127.0.0.1:8080 CUSTOMER_URL=http://127.0.0.1:8081 \
  BANK_URL=http://127.0.0.1:8082 PLAYGROUND_TOKEN=offline \
  "$bin/stepport" check --catalogue postgresql --strict --tags @P82 features
)
```

In [P82](../../acceptance/postgresql/features/history.feature) the bank approves
the first valid request and declines the second. Both return 201.
The [query](../../acceptance/postgresql/catalogue_test.go) reads all creations
for that customer in a stable order. Compare the [two rows](../../acceptance/fixtures/postgresql/history.json)
after replay and conflict. Expected IDs come from the original responses,
amounts from the requests and decisions from the bank mock.

```sh
python3 -B scripts/run_postgresql.py
```

Look for `TestPostgreSQLHistory/P82` and `TestPostgreSQLHistory/altered`.
The [second test](../../acceptance/postgresql/history_test.go) seeds two
approvals. It passes only when the reader reports
`mismatch at row 2 column status`. For this failure, verify the query order,
the decision expected for 9999 cents and the value saved for the second
request. Keep the full comparison. A row count alone would pass.

<a id="consumer"></a>
## Adapt the checks to another domain

```sh
go test -count=1 -run '^TestInventoryRecords$' ./redis
python3 -B scripts/check_consumer.py
```

The [inventory test](../../redis/consumer_test.go) supplies its own `sku`
binding. One definition reads a text label. The other converts the SKU to
uppercase for a JSON stock key. Both use the same matching step. The only
domain logic needed here is setting the SKU and mapping the key. The loopback
server verifies the reader's requests and supplies controlled replies.
Use a real primary to test permissions and expiry.

The [consumer check](../../scripts/check_consumer.py) exercises standalone
and existing Godog tests in a fresh module. It checks an inventory feature
that combines HTTP and both catalogues before installing the optional
readers. A successful static check cannot establish runtime behavior for
a combined service. The Playground runs Redis and
PostgreSQL separately. Redis collections, simultaneous writes to both stores
and arbitrary queries from Gherkin remain outside this workflow. To detect
a transient write, keep a history or count attempts independently.

<a id="rollback"></a>
## Return to v0.6.0

Restore the earlier features, fixtures, registrations, scripts and snippets
together. Remove calls to new APIs and options. Restore the saved module
files and CLI. To rehearse the rollback in the temporary
[quickstart module](getting-started.md#consumer) without a local `replace`,
use the shell where you set `consumer`.

```sh
cd "$consumer"
go get github.com/stepport/stepport-go@v0.6.0
go mod tidy
go mod verify
GOBIN="$consumer/bin" go install github.com/stepport/stepport-go/cmd/stepport@v0.6.0
go version -m "$consumer/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
```

Check that both the binary and module report `v0.6.0`. Rerun the original
tests in your environment. Rolling back the test library leaves external
state intact. Clean up only data owned by your run.
