<a id="overview"></a>
# Proposed PostgreSQL check for payment creation

After two identical requests, did the service store one payment and call
the bank once? This design for [#47](https://github.com/stepport/stepport-go/issues/47)
defines how to check both facts independently. It introduces no runnable
step, configuration key or driver. The CLI and [HTTP suite](payments.md#run)
keep their existing catalogue and need no database.

<a id="replay"></a>
## Observe creation and replay

Use the successful [P01 payment](../../acceptance/features/authorization.feature)
with the keyed requests from [P08](../../acceptance/features/idempotency.feature).
The runner's two executions of P01 use different customers. Only P08
repeats a request with the same key.

1. Start with a fresh customer UUID and a separate, unused UUID for
   `Idempotency-Key`. Confirm the customer has no rows. Use isolated
   customer and bank mocks with an approving bank response.
2. Send `POST /payments` with the [request fixture](../../acceptance/fixtures/requests/payment.json)
   and the key. Require HTTP 201 and the [authorised body](../../acceptance/fixtures/responses/payment-created.json).
   Save `$.id` as `paymentId`. Check `Location` equals `/payments/{paymentId}`
   and read the creation row immediately.
3. Set the one-request header again. Repeat the same customer, amount,
   currency and key. Expect 201, the original body, ID and `Location`, and
   the correlation header for this request. Read again. Both reads must
   find exactly one row with the original ID, the test customer, 1250
   centavos (BRL 12.50), `BRL` and `AUTHORIZED`.
4. Before cleanup, check the [independent WireMock journals](../../acceptance/authorization_test.go)
   across both requests. Expect one customer lookup and one bank
   `POST /authorizations` with the test inputs. Independently of the
   extension, use another connection to count all rows for this customer
   and check the stored fields. A successful HTTP lookup alone cannot
   prove persistence.

<a id="storage"></a>
## Playground creation record

By default the Playground keeps using memory. Explicitly enabling the
PostgreSQL fixture adds an immutable record in `playground.payment_creations`
for each new 201 decision. It does not change the existing routes. Later
edits, refunds and deletes affect the live payment only. Replaying a
creation never restores a deleted payment or writes another row.

| Column | PostgreSQL type | Required value |
|---|---|---|
| `id` | `uuid PRIMARY KEY` | Generated payment ID returned by the first POST |
| `customer_id` | `uuid NOT NULL` | Customer from the request, not unique |
| `amount` | `bigint NOT NULL` | Positive integer in centavos |
| `currency` | `text NOT NULL` | `BRL` |
| `status` | `text NOT NULL` | Initial bank decision, `AUTHORIZED` or `DECLINED` |

Keep the [Playground's key semantics](https://github.com/stepport/stepport-playground/blob/3ee229c63bd27c3c7e0066c0e28000aac178fbc0/docs/en/index.md#lifecycle).
The key spans customers in one running instance. Keep it in memory and
out of the relation. A request without a key, like P01, gets no replay
protection. Retrying it after a storage error could charge again.
There is no deduplication guarantee across restarts or multiple instances.

- Reject invalid input before any dependency call or write. A failed
  customer lookup releases the key. A changed valid input under a reserved
  key returns 409 `IDEMPOTENCY_CONFLICT` with no extra call or write.
- Concurrent identical requests share one attempt. Hold the reservation
  through the write. A cancelled waiter leaves the owner running.
- After a valid bank decision, generate the ID once and commit one insert
  under a bounded deadline. Only after commit confirmation may the service
  publish the payment in memory, dispatch any eligible notification and
  return 201. A fresh read on the primary must see the row at that point.
- After any bank attempt, retain the result for the supplied key, including errors.
  Preserve existing bank errors. If persistence fails after the bank call,
  return 503 `PAYMENT_STORAGE_UNAVAILABLE` without `Location`, in-memory
  payment or notification. Cache that failure even if the caller disconnects.
  A confirmed rollback leaves zero rows. A lost commit acknowledgement
  can leave zero or one. Fail the test on uncertainty and inspect the
  isolated database. Never retry the charge or insert for the same key.

<a id="read"></a>
## One read-only assertion

The proposed assertion takes a registered query name, ordered bound values
and one expected typed row. The test suite owns the fixed SQL for
`paymentByCustomer`. Features cannot supply SQL, identifiers or connection
strings. Bind the scenario's `customerId` as UUID parameter `$1` through
the driver. Reject a missing or invalid UUID before connecting.

```sql
SELECT id, customer_id AS "customerId", amount, currency, status
FROM playground.payment_creations
WHERE customer_id = $1
LIMIT 2
```

Use a separate role with only schema access and SELECT on this relation.
Run one read-only statement on the primary with a fresh snapshot. A
one-second budget covers connection acquisition, execution and reading
the result. Honour earlier caller deadlines. Cancellation before the read
prevents it, and cancellation during the read stops it and discards partial
results. Do not poll or retry. Keep setup, HTTP requests and writes outside
the read.

Check cardinality first. Zero rows means `missing`. A second row means
`duplicate`, even if only the first matches. Filtering by ID, amount or
status could hide that second row. Compare UUIDs by value, amounts as
signed 64-bit integers and text exactly. A null, wrong type or different
value is a `mismatch`. Take only the ID from the first response. Derive
all other expectations from the scenario and the approving mock.

A failed read, including a stream failure after the first row, cannot pass.
Distinguish `unavailable`, `timeout` and `cancelled` from row differences.
Report only the registered name, outcome and, where useful, a known column
or bounded count. Omit SQL, connection details, raw errors, keys, IDs,
parameters and row contents. Close rows and release the connection on
every path. The pool owner closes it. Report cleanup failures alongside
the original error with the same redaction.

<a id="verification"></a>
## Verify the design and select a service revision

The [portable examples](../../spec/postgresql.json) use synthetic IDs.
`responses` records creation and replay in order. `postBankFailure`
describes a separate failed insert or commit and its replay. Each case
supplies rows from the scoped read, a simulated read error or both.
The offline check compares these examples with the HTTP fixtures and
the expected outcomes. Run it from the StepPort Go root without a database.

```sh
go test -run '^TestPostgreSQLContract$' .
```

1. [Playground #21](https://github.com/stepport/stepport-playground/issues/21)
   will test the optional fixture, concurrent and conflicting replays and
   failures before and after commit. Record the tested merged commit after
   verifying both storage modes.
2. [StepPort Go #48](https://github.com/stepport/stepport-go/issues/48)
   will pin that full SHA, fetch it into a clean checkout, verify HEAD
   and build locally. Pin the PostgreSQL image by digest. Keep the current
   [HTTP runner](../../scripts/run_payment.py) independent. Register the
   extension explicitly in a separate Go integration suite with its own
   features and configuration. Run the HTTP suite again without PostgreSQL.
3. Give each run its own disposable database, service and mocks. Seed an
   unrelated customer and verify its row survives success and failure.
   Register bounded cleanup at acquisition, including for partial setup,
   cancellation and failure. Stop the service and close owned connections
   before removing only the run's resources. Never truncate shared data.
