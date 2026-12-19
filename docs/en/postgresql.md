<a id="overview"></a>
# Verify one payment in PostgreSQL

[P30](../../acceptance/postgresql/features/payment.feature) sends the same
keyed request twice. Each response must identify the same payment. The
database must contain one creation row for the customer and the bank must
have received one authorisation request.

The [Go extension](../../postgresql) is available in both
[v0.3.0](https://github.com/stepport/stepport-go/releases/tag/v0.3.0)
and the [v0.4.0 candidate](release-notes.md). The CLI and the [HTTP suite](payments.md#run)
keep their built-in catalogue and need no database.

<a id="run"></a>
## Run P30 in isolation

From the repository root, use Go 1.26, Python 3.12, Git and Docker Compose v2
with `--wait`. No credentials or running services are required.

```sh
python3 -B scripts/run_postgresql.py
```

The [runner](../../scripts/run_postgresql.py) verifies a fresh checkout of
[Playground 4a9504b](https://github.com/stepport/stepport-playground/tree/4a9504b84e14e655e033fa80046866307d457c4f)
and builds locally. To fetch the same commit from a local clone, append
`../stepport-playground` to the command. Each project has its own service,
two WireMock instances and [PostgreSQL 17.12](https://github.com/stepport/stepport-playground/blob/4a9504b84e14e655e033fa80046866307d457c4f/postgres/Dockerfile)
pinned by digest. The runner generates credentials, uses temporary loopback
ports and removes its resources even after a failed test or partial startup.

Expect `TestPostgreSQLPayment` to pass. The [integration suite](../../acceptance/postgresql)
uses the `acceptance` build tag. It also tests missing, duplicate and mismatched
rows and checks that another customer's row survives cleanup in every case.
Only the test harness needs administrative access to seed and remove its
own data. Use disposable databases and synthetic data.

<a id="read"></a>
## Register a read-only query

In the [quickstart module](getting-started.md#consumer), keep `revision` set
to the commit or tag used for the library. Install the extension and check
its registration against P30 without a database.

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

The [optional fixture](https://github.com/stepport/stepport-playground/blob/4a9504b84e14e655e033fa80046866307d457c4f/docs/en/postgresql.md#configuration)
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

The [idempotency key](https://github.com/stepport/stepport-playground/blob/4a9504b84e14e655e033fa80046866307d457c4f/docs/en/index.md#lifecycle)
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

Each assertion opens a fresh connection and runs one query in a read-only
transaction. One second covers connection, execution and reading. Earlier caller
deadlines apply. Cancellation prevents or stops the read. The extension
discards partial results, closes rows and releases the connection. It never
polls or retries.

| Outcome | Meaning |
|---|---|
| `missing` | No row for the customer |
| `duplicate` | A second row, even if the first matches |
| `mismatch` | One row with a null, wrong type or different value. Compare UUIDs by value, amounts as signed 64-bit integers and text exactly |
| `unavailable` | Connection, query or stream failure, even after a matching row |
| `timeout`, `cancelled` | Deadline exceeded or caller cancelled |

Diagnostics omit SQL, credentials, raw errors, parameters and row contents.
Connection cleanup has its own one-second deadline. Cleanup errors accompany
the original failure. Check the [portable cases](../../spec/postgresql.json)
and the extension without a database.

```sh
go test -run '^TestPostgreSQLContract$' .
go test ./postgresql ./acceptance/postgresql
```
