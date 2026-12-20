<a id="overview"></a>
# Verify payment replay in Redis

[P31](../../acceptance/redis/features/payment.feature) sends the same keyed
payment twice. Both responses must identify the original payment. The Redis
entry must keep its original expiry and the bank must receive one request.

The [v0.4.0 candidate](release-notes.md) adds the [read-only Go extension](../../redis).
The published [v0.3.0](https://github.com/stepport/stepport-go/releases/tag/v0.3.0) predates
this step. The CLI, [HTTP suite](payments.md#run) and
[PostgreSQL suite](postgresql.md#run) run independently of Redis.

<a id="run"></a>
## Run P31 in isolation

Use Go 1.26, Python 3.12, Git and Docker Compose v2 with `--wait`. From the
repository root, run the following command. To fetch the same revision from
a local clone, append `../stepport-playground`.

```sh
python3 -B scripts/run_redis.py
```

The [runner](../../scripts/run_redis.py) verifies a clean checkout of
[Playground 7f7536f](https://github.com/stepport/stepport-playground/tree/7f7536f3544afd59397ef571b3cc092626c22d9d)
and builds it locally. It starts two WireMock instances and a dedicated
[Redis 7.4.12 primary](https://github.com/stepport/stepport-playground/blob/7f7536f3544afd59397ef571b3cc092626c22d9d/redis/Dockerfile)
pinned by digest. Each run has fresh credentials and temporary loopback ports.

Expect `TestRedisPayment` to pass. The [integration suite](../../acceptance/redis)
runs P31 (`@needs-redis`) and five failure cases. It checks for an absent
entry, a different payment, a key without expiry, a changed expiry and
loss of a previously observed entry. A separate fixture account prepares
the test data. The suite checks that an unrelated entry survives scenario
cleanup. The runner removes its project even after a failure or partial startup.

<a id="register"></a>
## Register the assertion in Go

In the [quickstart module](getting-started.md#consumer), keep `revision` set
to the candidate commit. These commands check step matching against P31
without connecting to Redis.

```sh
go get "github.com/stepport/stepport-go/redis@$revision"
go test -count=1 -v -run '^TestRedisCatalogue$' github.com/stepport/stepport-go/acceptance/redis
```

Expect `TestRedisCatalogue` to pass. Use the [isolated runner](#run) to
execute the payment and verify the entry on a live primary.

Import `github.com/stepport/stepport-go/redis` in your Go test. Use synthetic
data on an isolated network. The connection uses no TLS. Pass the primary's
host and port as `addr` and the password for `payment_reader` as
`readerPassword`. Share a fresh lowercase UUID (`runID`) with the service.
Before the first payment, sample the primary's `TIME` and pass that instant
as a Go `time.Time` (`sampleTime`). The lifetime is fixed at 60 seconds.

```go
suite := stepport.New(stepport.WithConfig("stepport.yaml"))
suite.Use(httpclient.New(), httpmock.New(), redis.New(redis.Config{
    Name: "paymentReplay", Addr: addr, Password: readerPassword,
    RunID: runID, BeforeCreate: sampleTime,
}))
```

Use the [HTTP configuration](../../acceptance/redis/stepport.yaml) and a
[Go runner](core.md#standalone). After each request, repeat the same step.

```gherkin
And the Redis record "paymentReplay" for "key" should keep payment "paymentId" and its expiry
```

The first argument selects the registered record by its case-sensitive
name. Start the name with an ASCII letter or underscore, followed by up to
62 ASCII letters, digits or underscores. The other arguments name scenario
variables. Set `key` to the UUID sent in `Idempotency-Key` and save the first
response's `$.id` as `paymentId`. Both must be lowercase, hyphenated UUIDs.
An unknown record or invalid binding fails before connecting. Features
cannot supply endpoints, commands, prefixes or key patterns. Keep credentials
out of features, fixtures and logs.

<a id="replay"></a>
## Check creation and replay

1. Start with a fresh customer and key. Confirm the exact Redis key is absent.
2. Send `POST /payments` with [1250 centavos in BRL](../../acceptance/fixtures/requests/payment.json),
   `Idempotency-Key` and `X-Correlation-ID`. Require 201, the
   [authorised body](../../acceptance/fixtures/responses/payment-created.json)
   and the current trace. Save `paymentId`, check `Location` and read the
   entry immediately.
3. Set both one-request headers again. Keep the key and input, change the
   trace. Require 201, the original body and location, and the new trace.
   Read again. Both reads must find the original ID and the same absolute
   expiry while the key is live.
4. The [test harness](../../acceptance/redis/payment_test.go) independently checks
   the Redis value and expiry over a second connection and inspects both
   WireMock journals for one customer lookup and one bank `POST /authorizations`
   with the original input and first trace. The
   [service tests](https://github.com/stepport/stepport-playground/blob/7f7536f3544afd59397ef571b3cc092626c22d9d/internal/payments/redis_replay_test.go)
   count write attempts because an unchanged entry can hide a rejected second write.

<a id="record"></a>
## Understand the temporary entry

The [Playground fixture](https://github.com/stepport/stepport-playground/blob/7f7536f3544afd59397ef571b3cc092626c22d9d/docs/en/redis.md#configuration)
requires Redis 7 or newer. The service uses memory by default and rejects
enabling Redis and PostgreSQL together.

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

For a new keyed `AUTHORIZED` or `DECLINED` payment the service issues one
`SET <key> <paymentId> NX PX 60000`. It waits for confirmation before publishing
the payment, sending any eligible notification or returning 201. A primary
read must then find the entry. Edits, refunds and deletes leave it unchanged.

<a id="lifecycle"></a>
## Preserve the payment guarantee

The [Playground reservation](https://github.com/stepport/stepport-playground/blob/7f7536f3544afd59397ef571b3cc092626c22d9d/docs/en/index.md#lifecycle)
in memory decides whether the bank may be called. Redis exposes the
original ID for a limited time. Expiry or loss of the entry never releases
the reservation. On the same instance an identical replay still returns
the original result, even after expiry or deletion, without restoring a
payment, writing Redis or contacting dependencies again. A restart or a
different instance can allow a new charge.

- Invalid input triggers no calls. A failed customer lookup releases the
  reservation. The service retains bank errors and timeouts without a write.
- If the customer, amount or currency changes and the input remains valid,
  the service returns 409 `IDEMPOTENCY_CONFLICT` without touching the entry
  or calling dependencies, even during an outstanding attempt. Identical
  concurrent requests share one attempt. A cancelled waiter leaves the
  owner running.
- Without write confirmation the service retains 503
  `PAYMENT_STORAGE_UNAVAILABLE` for the key, even on client disconnect.
  There is no `Location`, live payment, notification or retry. A rejected
  write to an empty key leaves no entry. A lost acknowledgement can leave
  zero or one. An `NX` collision preserves the pre-existing entry.

<a id="read"></a>
## Observe one key without mutation

Restrict `payment_reader` to this run's key prefix and the commands below.
Keep setup, payments and writes outside the assertion.

The extension opens one fresh connection to the primary. It runs `GET`,
`PEXPIRETIME` and `TIME` in that order inside one `MULTI` / `EXEC`. Both key
commands use the same derived key. The clock uses Unix milliseconds,
`seconds * 1000 + floor(microseconds / 1000)`.

One second covers connection, authentication, execution and reading. Earlier
caller deadlines apply. Cancellation prevents or stops the read. The extension
discards partial data and closes the connection without polling or retrying.

| Outcome | Condition |
|---|---|
| `cancelled`, `timeout` | Caller cancellation or elapsed deadline. |
| `unavailable` | Connection, permission, transaction or stream failure, incomplete or inconsistent replies, or a clock earlier than the sample. |
| `wrongType` | A complete reply reports `WRONGTYPE` for the value. |
| `missing` | Null value and expiry −2. A naturally expired key normally looks missing. |
| `mismatch` | The string differs from the expected ID byte for byte. |
| `persistent` | Expiry −1 means the entry has no deadline. |
| `expired` | A returned value has no positive time left. |
| `invalidTTL` | More than 60,000 ms remain, or the first deadline predates `BeforeCreate.UnixMilli() + 60000`. |
| `changedExpiry` | The absolute deadline differs from the first successful observation. |
| `match` | The expected value is live and all applicable checks pass. |

The first successful read saves the payment ID and absolute deadline for
this scenario, registration and exact key. Failed reads leave them intact.
In the [examples](../../spec/redis.json) a renewal can
reduce the remaining lifetime from 59,920 to 59,500 ms while postponing the
deadline by 4,880 ms. Checking the remaining time alone would miss it.

Diagnostics omit credentials, addresses, raw errors, keys, digests, IDs,
command arguments and values. Redacted cleanup errors accompany the
original failure.

<a id="verification"></a>
## Verify the contract

Run the [offline check](../../redis_contract_test.go) from the StepPort Go
root. It checks the synthetic exchanges against the HTTP fixtures and
evaluates the [portable cases](../../spec/redis.json) without Docker.

```sh
go test -run '^TestRedisContract$' .
go test ./redis ./acceptance/redis
```

The counters cover creation, replay, conflict and a replay after expiry
on one instance. `postBankFailure` describes a separate attempt and replay.
Each case replaces the second read independently, except `onCreate` cases
which replace the first. Use controlled time for expiry tests, without sleeps.

<a id="cleanup"></a>
## Isolate each run

Use a disposable service, primary and mocks. Register bounded cleanup as
resources are acquired, including on partial startup, cancellation and
failure. Stop writers first. Leave uncertain or foreign entries alone.
If your harness must remove an individual key, check its value and delete
it atomically only when it belongs to the test. Never scan, delete by
pattern or flush a database. Close clients and tear down only the run's
resources.
