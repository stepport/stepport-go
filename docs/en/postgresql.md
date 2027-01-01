<a id="overview"></a>
# Verify payments and complete histories in PostgreSQL

[P30](../../acceptance/postgresql/features/payment.feature) sends the same
keyed request twice. Each response must identify the same payment. The
database must contain one creation row for the customer and the bank must
have received one authorisation request.

The P30 step in the [Go extension](../../postgresql) works with [v0.5.0](https://github.com/stepport/stepport-go/releases/tag/v0.5.0)
and [v0.6.0](https://github.com/stepport/stepport-go/releases/tag/v0.6.0). The CLI and the [HTTP suite](payments.md#run)
run without a database.

<a id="run"></a>
## Run the isolated PostgreSQL suite

From the repository root, use Go 1.26, Python 3.12, Git and Docker Compose v2
with `--wait`. No credentials or running services are required.

```sh
python3 -B scripts/run_postgresql.py
```

The [runner](../../scripts/run_postgresql.py) verifies a fresh checkout of
[Playground b55818b](https://github.com/stepport/stepport-playground/tree/b55818ba2bd4fd8704023e6671e9e5bac90f88ea)
and builds locally. To fetch the same commit from a local clone, append
`../stepport-playground` to the command. Each project has its own service,
two WireMock instances and [PostgreSQL 17.12](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/postgres/Dockerfile)
pinned by digest. The runner generates credentials, uses temporary loopback
ports and removes its resources even after a failed test or partial startup.

Expect `TestPostgreSQLPayment` to pass. The [integration suite](../../acceptance/postgresql)
uses the `acceptance` build tag. It also tests missing, duplicate and mismatched
rows and checks that another customer's row survives cleanup in every case.
Only the test harness needs administrative access to seed and remove its
own data. Use disposable databases and synthetic data.

The same command runs `TestPostgreSQLHistory` for
[P82 and P83](../../acceptance/postgresql/features/history.feature) and ten
negative controls. Repeat it to check isolation. P82 reads after each of
five POSTs. Invalid input leaves no rows or downstream calls. One approval
and one decline for the same customer both return 201. Replaying the first
payment and conflicting on its key leave exactly two rows, two customer
lookups and two bank calls. A second connection verifies the original IDs,
amounts, currency and decisions independently. P83 uses a controlled
projection. The payment schema and integer cents stay unchanged.

`TestPostgreSQLWait` covers [P85](#wait), delayed visibility, timeout
and cancellation. The harness verifies that waiting never repeats the POST.

<a id="rows"></a>
## Compare a complete result

The [v0.9.0 candidate](getting-started.md#consumer) keeps `NewResults`
from v0.7.0. For one row on v0.6.0, keep [the existing registration](#read).
If the question is simply how many payments exist, a registered `SELECT COUNT(*) AS n FROM playground.payment_creations WHERE customer_id = $1`
returns one `BigInt` row even for zero. Use the complete result to detect
a repeated ID, a changed amount or an incorrect decision at the same count.

In your Go suite, import `github.com/stepport/stepport-go/postgresql` and
provide the dedicated reader URL. Register the query once.

```go
history := postgresql.Result{
    Query: postgresql.Query{
        Name: "paymentHistory",
        SQL: `SELECT id, customer_id AS "customerId", amount, currency, status
              FROM playground.payment_creations
              WHERE customer_id = $1 ORDER BY amount, id`,
        Bindings: []postgresql.Type{postgresql.UUID},
        Columns: map[string]postgresql.Type{
            "id": postgresql.UUID, "customerId": postgresql.UUID,
            "amount": postgresql.BigInt, "currency": postgresql.Text,
            "status": postgresql.Text,
        },
    },
    MaxRows: 10, MaxBytes: 4096,
}
suite.Use(postgresql.NewResults(postgresql.Reader{
    URL: os.Getenv("POSTGRES_READER_URL"),
}, history))
```

Supply additional results as arguments. To include the P30 step in this
suite, put the original queries in `Reader.Queries`. Every name must be
unique. In the feature, choose the name and a JSON or YAML fixture. The
[example](../../acceptance/fixtures/postgresql/history.json) uses the
customer from the input and the two IDs saved from the original responses.

```gherkin
And the PostgreSQL query "paymentHistory" should return rows using "postgresql/history.json"
```

```json
{
  "bindings": ["${customerId}"],
  "order": "ordered",
  "expected": [
    {"id":"${paymentId}", "customerId":"${customerId}", "amount":1250, "currency":"BRL", "status":"AUTHORIZED"},
    {"id":"${declinedId}", "customerId":"${customerId}", "amount":9999, "currency":"BRL", "status":"DECLINED"}
  ]
}
```

- For [no rows](../../acceptance/fixtures/postgresql/empty.json), use
  `"expected": []`. The reader checks column names and PostgreSQL types
  even when no rows arrive. A denied or interrupted read always fails.
- Always specify `order`. Use `ordered` with a deterministic SQL `ORDER BY`
  including a tie-breaker. Avoid filtering by expected IDs or limiting the
  query to the expected count. Use [`unordered`](../../acceptance/fixtures/postgresql/unordered.json)
  for a multiset. Two copies of a row require two matches. Column order is free.
- Include every column exactly once. Values are literal after placeholder
  expansion. Only columns listed in `Result.Nullable` accept SQL NULL,
  written as `null`. Omitting a column fails even if it is nullable.

<a id="types"></a>
### Choose the column types

Bindings are positional and non-null. Only `UUID`, `BigInt` and `Text`
are valid for parameters. The [typed projection](../../acceptance/fixtures/postgresql/details.json)
uses the additional types for **results only**. Each SQL type must match
the registered type exactly.

| Go type | PostgreSQL | Fixture |
|---|---|---|
| `UUID`, `BigInt`, `Text` | `uuid`, `bigint`, `text` | Hyphenated UUID, signed 64-bit integer, UTF-8 string without NUL. Empty text is a value. |
| `Boolean` | `boolean` | `true` or `false` |
| `Numeric` | `numeric` | Exact number or decimal string in JSON number syntax. `"1.20"` equals `1.2`. No rounding. |
| `Date` | `date` | Calendar date such as `"2024-02-29"` |
| `TimestampTZ` | `timestamptz` | RFC 3339 with `T`, a zone (`Z` or ±HH:MM) and up to six fractional digits. Compare instants in UTC. |
| `JSON`, `JSONB` | `json`, `jsonb` | Wrap the document as `{"json":value}`. `{"json":null}` is JSON null. Object order is free, arrays retain order and missing fields differ from null. |

Years must fall within 0001–9999, including after UTC conversion. Decimal
tokens, including JSON numbers, allow at most 4096 bytes and an explicit
exponent from −4096 through 4096. JSON permits 128 levels of containers.
Duplicate keys in received JSON, non-finite values, floats supplied by Go
and unsupported types fail. PostgreSQL can normalize JSONB before reading.

<a id="limits"></a>
### Diagnose a result

The [registered SELECTs](../../acceptance/postgresql/catalogue_test.go)
have at most 64 columns. `MaxRows` defaults to 100, up to 1000. `MaxBytes`
defaults to 1 MiB, up to 4 MiB of text-format field data across all rows.
Normalized expected cells have a separate 4 MiB total limit. The reader
uses UTF-8, ISO dates and UTC. The [read and cleanup budgets](#verification)
apply to both steps. Unordered comparison counts complete rows without
trying permutations.

For `invalid columns`, check aliases and SQL types. For `invalid value`,
check the reported column and nullability. For `missing rows` or
`extra rows`, check the filter and creation history. A mismatch names
the first differing row and column in ordered mode or the first unmatched
expected row in unordered mode. Row numbers start at one. A row or byte
limit fails the assertion without accepting a truncated prefix.
Run the [row cases](../../spec/postgresql-rows.json) and
[value cases](../../spec/postgresql-values.json) with `go test ./postgresql`.

<a id="wait"></a>
## Wait for rows and reuse a payment ID

In [P85](../../acceptance/postgresql/features/wait.feature) submit one payment.
A separate connection checks the committed creation immediately after 201.
Keep the original ID as `paymentId` in [first.json](../../acceptance/fixtures/postgresql/first.json).
The [registered query](../../acceptance/postgresql/catalogue_test.go) uses a
deterministic order. Only missing, extra or different rows permit another
complete SELECT under the [shared deadline](persistence.md#observations).

```gherkin
    And the PostgreSQL query "paymentHistory" should return rows using "postgresql/first.json" within "3s"
    And I save the PostgreSQL result "paymentHistory" field "$[0].id" as "storedPaymentId"
```

The [GET endpoint](../../acceptance/postgresql/stepport.yaml) uses
`/payments/${storedPaymentId}`. Compare its response with the original
ID, amount, currency, customer and decision. The runner also checks one
POST, one GET, one customer lookup and one authorization.

Capture from `postgresql.rows` or `postgresql.wait`. The root is the actual
array. Use zero-based positions for ordered rows. Only a singleton allows
capture in unordered mode. Empty results and the legacy one-row check
leave no snapshot. BigInt and Numeric preserve exact digits as `json.Number`.
Booleans stay boolean. Text, UUID, ISO date and UTC timestamp are strings.
SQL NULL becomes a stored null. A JSON column keeps its `{"json": ...}`
wrapper, so a JSON null differs from SQL NULL. Select the inner value
with the `.json` member. A missing member fails selection.

For delayed visibility, the isolated harness holds a fixture insert in a
transaction. Only the administrator reads scan counters and commits after
two scans, keeps the row hidden through timeout or cancels the caller.
These controls issue no HTTP actions. The application still commits before
201. Run the suite twice for fresh customers and rollback checks.

<a id="read"></a>
## Register a single-row query

For the v0.9.0 candidate, keep `revision` set to
`46e9572e95995bff199ea9927f08d24c8ee2035e` in the [quickstart module](getting-started.md#consumer).
Use this commit for the example, CLI, library and extension.
Install the extension and check the registered forms without a database.

```sh
go get "github.com/stepport/stepport-go/postgresql@$revision"
go test -count=1 -v -run '^TestPostgreSQLCatalogue$' github.com/stepport/stepport-go/acceptance/postgresql
```

Expect `TestPostgreSQLCatalogue` to pass. This checks step matching.
Use the [isolated runner](#run) to execute the payment and read its row.

Import `github.com/stepport/stepport-go/postgresql` in your Go test. Use a
`postgres://` or `postgresql://` URL with a user, host and database on the
primary. Give the reader schema access and only `SELECT` on the target table.
Keep credentials out of features, fixtures and logs. The
[configuration](../../acceptance/postgresql/stepport.yaml) covers HTTP and
fixtures. The suite supplies the URL and trusted, fixed SQL directly in Go.

```go
suite := stepport.New(stepport.WithConfig("stepport.yaml"))
suite.Use(httpclient.New(), httpmock.New(), postgresql.New(
    os.Getenv("POSTGRES_READER_URL"),
    postgresql.Query{
        Name: "paymentByCustomer",
        SQL: `SELECT id, customer_id AS "customerId", amount, currency, status
              FROM playground.payment_creations
              WHERE customer_id = $1
              LIMIT 2`,
        Bindings: []postgresql.Type{postgresql.UUID},
        Columns: map[string]postgresql.Type{
            "id": postgresql.UUID, "customerId": postgresql.UUID,
            "amount": postgresql.BigInt, "currency": postgresql.Text,
            "status": postgresql.Text,
        },
    },
))
```

Use the [standalone or existing Godog runner](core.md#standalone) with this
suite. The feature selects a registered name and a [fixture](../../acceptance/fixtures/postgresql/payment.json).
It cannot supply SQL, column identifiers or a connection string.

```gherkin
And the PostgreSQL query "paymentByCustomer" should return one row using "postgresql/payment.json"
```

```json
{
  "bindings": ["${customerId}"],
  "expected": {
    "id": "${paymentId}", "customerId": "${customerId}",
    "amount": 1250, "currency": "BRL", "status": "AUTHORIZED"
  }
}
```

Use one fixed `SELECT` per [registered query](../../acceptance/postgresql/catalogue_test.go).
Names are case-sensitive. Use unique query names and exact column names.
Start each name with an ASCII letter or underscore, followed by up to 62
ASCII letters, digits or underscores. Alias other column names in the SQL.
The supported types are `UUID`, `BigInt` and `Text`. The JSON or YAML fixture
contains only `bindings` in parameter order and `expected` with one non-null
value per column. Use a hyphenated UUID and an unquoted signed 64-bit
integer. A missing or invalid UUID fails before connection. The driver binds
`customerId` to `$1`. Filter only by customer so a different ID cannot hide a
duplicate. `LIMIT 2` is enough to distinguish zero, one and multiple rows.
Only `paymentId` comes from the response. The test inputs and approving mock
supply all other expectations.

<a id="replay"></a>
## Observe creation and replay

1. Use a fresh customer UUID and a separate UUID for `Idempotency-Key`.
   Start with no rows for that customer.
2. Send the [payment](../../acceptance/fixtures/requests/payment.json).
   Require 201 and the [authorised body](../../acceptance/fixtures/responses/payment-created.json).
   Save `$.id` as `paymentId`, check `Location` and read the row immediately.
3. Set the one-request key header again. Replay the same payment. Require
   201, the same ID, body and `Location`, and the current correlation header.
   Read again. Both reads must find one matching row for 1250 centavos (BRL 12.50).
4. Independently check the row count and fields over another connection.
   Check both WireMock journals for one customer lookup and one bank
   `POST /authorizations` with the test inputs.

<a id="storage"></a>
## Playground creation record

The [optional fixture](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/en/postgresql.md#configuration)
stores each new 201 decision in `playground.payment_creations`. Edits, refunds
and deletes affect only the live payment. Replaying a creation never restores
a deleted payment or inserts another row.

| Column | PostgreSQL type | Required value |
|---|---|---|
| `id` | `uuid PRIMARY KEY` | Generated payment ID returned by the first POST |
| `customer_id` | `uuid NOT NULL` | Customer from the request, not unique |
| `amount` | `bigint NOT NULL` | Positive integer in centavos |
| `currency` | `text NOT NULL` | `BRL` |
| `status` | `text NOT NULL` | Initial bank decision, `AUTHORIZED` or `DECLINED` |

The [idempotency key](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/en/index.md#lifecycle)
spans customers in one running instance and lives only in memory. Invalid
input triggers no calls or writes. A failed customer lookup releases the key.
Changed valid input returns 409 `IDEMPOTENCY_CONFLICT` without another call
or write. Concurrent identical requests share one attempt through commit,
even if a waiter cancels.

After a bank attempt, the service retains even an error for that key,
including after client disconnect. A confirmed insert precedes publication
in memory, any notification and 201. A storage failure returns 503
`PAYMENT_STORAGE_UNAVAILABLE` without `Location`, live payment or notification.
A confirmed rollback leaves zero rows. A lost commit acknowledgement can
leave zero or one. Fail the test on uncertainty. Replaying with the same
key repeats neither the charge nor the insert. Retrying without a key,
after restart or on another instance could charge again.

<a id="verification"></a>
## Interpret results

Each immediate assertion opens a fresh connection and runs one query in a read-only
transaction. One second covers connection, execution and reading. Earlier caller
deadlines apply. Cancellation prevents or stops the read. The extension
discards partial results, closes rows and releases the connection.
Only [explicit waits](#wait) repeat a complete query.

| Outcome | Meaning |
|---|---|
| `missing` | No row for the customer |
| `duplicate` | A second row, even if the first matches |
| `mismatch` | One row with a null, wrong type or different value. Compare UUIDs by value, amounts as signed 64-bit integers and text exactly |
| `unavailable` | Connection, query or stream failure, even after a matching row |
| `timeout`, `cancelled` | Deadline exceeded or caller cancelled |

Diagnostics omit SQL, credentials, raw errors, parameters and row contents.
For immediate checks, cleanup has its own one-second deadline. Cleanup errors accompany
the original failure. Check the [portable cases](../../spec/postgresql.json)
and the extension without a database.

```sh
go test -run '^TestPostgreSQLContract$' .
go test ./postgresql ./acceptance/postgresql
```
