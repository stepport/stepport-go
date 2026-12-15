<a id="overview"></a>
# Proposed Redis check for payment replay

Did the second request return the original payment without extending the
lifetime of its Redis entry or calling the bank again? This proposal for
[#58](https://github.com/stepport/stepport-go/issues/58) adds portable examples
and an offline test. It introduces no driver, runnable step or configuration.
The CLI, [HTTP suite](payments.md#run) and [PostgreSQL suite](postgresql.md#run)
keep their existing contracts and need no Redis server.

<a id="replay"></a>
## Check creation and replay

Use the [P08 replay and P09 conflict](../../acceptance/features/idempotency.feature)
with an approving bank and isolated customer and bank mocks.

1. Choose distinct, fresh lowercase UUIDs for the run, customer, idempotency
   key and each request trace. Check that the exact Redis key is absent.
   Sample the primary's time as `beforeCreateMs` before the first POST.
2. Send `POST /payments` with [1250 centavos in BRL](../../acceptance/fixtures/requests/payment.json),
   `Idempotency-Key` and `X-Correlation-ID`. Require 201, the
   [authorised body](../../acceptance/fixtures/responses/payment-created.json)
   and the current trace. Save only `$.id` as `paymentId`. Check
   `Location` equals `/payments/{paymentId}`. Read the entry immediately.
3. Set both one-request headers again. Keep the key and input, change the
   trace. Require 201, the original body and location, and the new trace.
   Read again. Both reads must find the original ID and the same absolute
   expiry while the key is live.
4. Before cleanup, inspect the [WireMock journals](../../acceptance/authorization_test.go)
   independently. Require one customer lookup and one bank
   `POST /authorizations` with the test inputs and first trace. A second
   connection must confirm the Redis value and expiry independently of the
   extension. Instrument the service writer in its own tests to count one
   write attempt. An unchanged entry alone cannot detect a rejected second write.

<a id="record"></a>
## Define the temporary entry

The proposed Playground fixture uses a dedicated Redis 7 or newer primary.
Keep it opt-in and separate from PostgreSQL. Reject enabling both stores
together before serving requests. The default service stays in memory.

| Field | Contract |
|---|---|
| Key | `playground:<runId>:idempotency:<digest>` |
| Owner | One service instance per disposable run. The runner generates a fresh lowercase UUID `runId` and passes it to the service and suite. |
| Digest | Lowercase hexadecimal SHA-256 of the exact header value bytes received by the handler. No case conversion, customer ID or trace. |
| Value | Redis string containing only the original payment ID as a lowercase UUID, with no quotes or newline. |
| Lifetime | 60,000 ms from the successful write on the primary. No refresh on reads, replay or conflict. |

The synthetic test uses a UUID as the key. The HTTP service continues to
accept an opaque, nonblank key. Two customers using the same key on one
instance address the same reservation. An unkeyed payment has no Redis entry.

After an `AUTHORIZED` or `DECLINED` decision for a new keyed payment, hold
the reservation and issue one bounded `SET <key> <paymentId> NX PX 60000`.
Require confirmation before publishing the payment in memory, sending any
eligible notification or returning 201. A fresh primary read must see the
entry at that point. Edits, refunds and deletes leave the entry unchanged.

<a id="lifecycle"></a>
## Preserve the payment guarantee

The [Playground reservation](https://github.com/stepport/stepport-playground/blob/d50e40c37285208368d3e02e2920abae710ee002/docs/en/index.md#lifecycle)
in memory decides whether the bank may be called. Redis exposes the
original ID for a limited time. Expiry or loss of the entry never releases
the reservation. On the same instance an identical replay still returns
the original result, even after expiry or deletion, without restoring a
payment, writing Redis or contacting dependencies again. A restart or a
different instance can allow a new charge.

- Reject invalid input before dependency calls. A failed customer lookup
  releases the reservation. After any bank attempt retain the outcome for
  the key, including errors and timeouts. Preserve bank errors without a write.
- Compare the decoded customer ID, amount and currency. A changed valid
  input, including a different customer or 9999 centavos, returns 409
  `IDEMPOTENCY_CONFLICT` without touching the entry or calling dependencies,
  even during an outstanding attempt. Identical concurrent requests share
  one attempt. A cancelled waiter leaves the owner running.
- If the write fails or its acknowledgement is lost, retain 503
  `PAYMENT_STORAGE_UNAVAILABLE` for the key, even on client disconnect.
  Return no `Location`, publish no live payment and send no notification.
  Never retry the charge or write. A rejected write to an empty key leaves
  no entry. A lost acknowledgement can leave zero or one. Treat an `NX`
  collision as a failure and preserve the pre-existing entry.

<a id="read"></a>
## Observe one key without mutation

The Go suite registers `paymentReplay` with its connection settings, run ID,
lifetime and pre-request time sample. Bind the synthetic key and expected
payment ID from the scenario. Reject an unknown name or invalid UUID
before connecting. Features cannot supply endpoints, commands, prefixes or
key patterns. Use a separate reader restricted to this run's prefix and the
commands below.

On one fresh primary connection, execute `GET`, `PEXPIRETIME` and `TIME`
in that order inside one `MULTI` / `EXEC`. Both key commands use the same
derived key. Require a complete three-part reply. Use Redis time in Unix
milliseconds, `seconds * 1000 + floor(microseconds / 1000)`. Keep setup,
payments and writes outside the read. Do not poll or retry.

One second covers connecting, executing and reading. Honour earlier caller
deadlines. Cancellation prevents or stops the read. Discard partial data.
Close the connection on every path. Check outcomes in this order.

| Outcome | Condition |
|---|---|
| `cancelled`, `timeout` | Caller cancellation or elapsed deadline. |
| `unavailable` | Connection, permission, transaction or stream failure, incomplete or inconsistent replies, or a clock earlier than the sample. |
| `wrongType` | A complete reply reports `WRONGTYPE` for the value. |
| `missing` | Null value and expiry −2. A naturally expired key normally looks missing. |
| `mismatch` | The string differs from the expected ID byte for byte. |
| `persistent` | Expiry −1 means the entry has no deadline. |
| `expired` | A returned value has no positive time left. |
| `invalidTTL` | More than 60,000 ms remain, or the first deadline predates `beforeCreateMs + 60000`. |
| `changedExpiry` | The absolute deadline differs from the first successful observation. |
| `match` | The expected value is live and all applicable checks pass. |

Save the first successful deadline only for this scenario, registration
and exact key. Never overwrite it on failure. Compare absolute milliseconds
on subsequent reads. In the [examples](../../spec/redis.json) a renewal can
reduce the remaining lifetime from 59,920 to 59,500 ms while postponing the
deadline by 4,880 ms. Checking the remaining time alone would miss it.

Report only the registered name and outcome. Omit credentials, addresses,
raw errors, keys, digests, IDs, command arguments and values. Keep cleanup
errors alongside the original failure with the same redaction.

<a id="verification"></a>
## Verify the contract

Run the [offline check](../../redis_contract_test.go) from the StepPort Go
root. It checks the synthetic exchanges against the HTTP fixtures and
evaluates the [portable cases](../../spec/redis.json) without Docker.

```sh
go test -run '^TestRedisContract$' .
```

The counters cover creation, replay, conflict and a replay after expiry
on one instance. `postBankFailure` describes a separate attempt and replay.
Each case replaces the second read independently, except `onCreate` cases
which replace the first. Use controlled time for expiry tests, without sleeps.

1. [Playground #25](https://github.com/stepport/stepport-playground/issues/25)
   will verify the fixture independently, including contention, expiry,
   loss and write failures. Pin the Redis image by digest and record the
   tested merged service commit.
2. [StepPort Go #59](https://github.com/stepport/stepport-go/issues/59)
   will verify and build that exact SHA in a clean checkout, explicitly
   register the extension in an isolated Go suite and exercise these cases.
   Rerun HTTP and PostgreSQL separately. Keep the existing pin until then.
3. Give each run its own disposable Redis server, service and mocks.
   Register bounded cleanup as resources are acquired, including on partial
   startup, cancellation and failure. Stop writers first. A separate harness
   may remove only a known, owned key with an atomic value check. Leave
   uncertain or foreign entries alone. Never scan, delete by pattern or
   flush a database. Check an unrelated sentinel survives scenario cleanup,
   then close clients and tear down only the run's resources.
