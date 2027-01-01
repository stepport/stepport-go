<a id="overview"></a>
# Verify payment replay and report records in Redis

[P31](../../acceptance/redis/features/payment.feature) sends the same keyed
payment twice. Both responses must identify the original payment. The Redis
entry must keep its original expiry and the bank must receive one request.

The P31 step in the [read-only Go extension](../../redis) works with [v0.5.0](https://github.com/stepport/stepport-go/releases/tag/v0.5.0)
and [v0.6.0](https://github.com/stepport/stepport-go/releases/tag/v0.6.0). The CLI, [HTTP suite](payments.md#run)
and [PostgreSQL suite](postgresql.md#run) run independently of Redis.

<a id="run"></a>
## Run the isolated Redis profiles

Use Go 1.26, Python 3.12, Git and Docker Compose v2 with `--wait`. From the
repository root, run the following command. To fetch the same revision from
a local clone, append `../stepport-playground`.

```sh
python3 -B scripts/run_redis.py
```

The [runner](../../scripts/run_redis.py) verifies a clean checkout of
[Playground b55818b](https://github.com/stepport/stepport-playground/tree/b55818ba2bd4fd8704023e6671e9e5bac90f88ea)
and builds it locally. It starts two WireMock instances and a dedicated
[Redis 7.4.12 primary](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/redis/Dockerfile)
pinned by digest. Each run has fresh credentials and temporary loopback ports.

Expect `TestRedisPayment` to pass. The [integration suite](../../acceptance/redis)
runs P31 (`@needs-redis`) and five failure cases. It checks for an absent
entry, a different payment, a key without expiry, a changed expiry and
loss of a previously observed entry. A separate fixture account prepares
the test data. The suite checks that an unrelated entry survives scenario
cleanup. The runner removes its project even after a failure or partial startup.

The runner then starts a separate project for `TestRedisReports`.
P78–P81 check the snapshot of two payments, release after a third payment,
a failed job and repeated GETs. An independent connection checks the value
and absolute expiry. Five controls substitute the ID, change the count,
extend the deadline by 1 ms, use a list and deny a read. Repeat the command
for a fresh run. Both suites require every expected test exactly once.

The report suite also covers [P84](#wait) and three waits that must time
out for a stale ID, a recomputed count and a missing report.

<a id="records"></a>
## Check a named record

The [v0.9.0 candidate](getting-started.md#consumer) keeps `NewRecords` and
the [report scenarios](../../acceptance/redis/features/reports.feature) from
v0.7.0. The v0.6.0 reader supports P31 only. For a held report,
register the scoped reader once with the same run ID as the
[service](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/en/persistence.md#reports).
Use synthetic data and an isolated network. The reader uses plain TCP.

```go
suite.Use(redis.NewRecords(redis.Reader{
    Addr: addr, Username: "report_reader", Password: readerPassword,
    MaxBytes: 4096,
}, redis.Record{
    Name: "reportResult", Prefix: "playground:" + runID + ":reports:",
    Bindings: []string{"reportId"}, Format: redis.JSON, TTL: 120 * time.Second,
}))
```

Pass additional `redis.Record` arguments for other names. Set `Reader.Replay`
to a pointer to the original `redis.Config` to include P31 in the same suite.
See the [inventory test](../../redis/consumer_test.go) for a different reader,
a custom key and two persistent strings.

Save the opaque ID from the 202 as `reportId`. Choose the assertion for each
moment. Use the first line just before releasing a held report. Use the other
two after polling its HTTP status to completion. A match includes presence.

```gherkin
And the Redis record "reportResult" for "reportId" should be absent
And the Redis record "reportResult" for "reportId" should be present
And the Redis record "reportResult" for "reportId" should match "redis/report.json"
```

- **Key**. Prefixes contain one or more colon-terminated segments, up to
  256 bytes in total. Names and allowed variable names are case-sensitive
  identifiers. Bind a string of 1–128 ASCII letters, digits, dots, underscores
  or hyphens. The default key appends it to the prefix. A pure `Key` function
  can instead return a full key under the prefix with one such suffix. Unknown
  names, disallowed bindings and scope violations fail before connecting.
- **Content**. Use `redis.Text` with a UTF-8 `.txt` or `.text` fixture for
  exact equality including whitespace. Use `redis.JSON` with a JSON or YAML
  fixture for [structural comparison](assertions.md), including matchers and
  literal placeholder results. Empty text and JSON `null` are present values.
  Presence checks validate the representation. Collections are unsupported.
- **Time**. Zero TTL requires a persistent string. For a positive whole number
  of milliseconds, confirm absence immediately before creation or supply a
  Redis `TIME` sample in `Record.BeforeCreate` before submitting an automatic
  job. The first successful presence or match requires a future deadline in
  `[before + TTL, now + TTL]`, inclusive. A later absence can narrow the
  initial window. Each later successful read of that record and key in the
  scenario must have exactly the original absolute expiry. Remaining time
  decreases naturally. Failed checks never establish or replace a deadline.

Each read uses one connection and one second or the earlier caller deadline.
Inside `MULTI` / `EXEC`, read `GETRANGE key 0 MaxBytes`, `PEXPIRETIME` and
`TIME`. The inclusive end detects one excess byte. The default limit is
64 KiB, the maximum 1 MiB. Only an empty range with expiry −2 and a valid
clock proves absence at that instant. Only [explicit waits](#wait) repeat a
read. All checks exclude scans and writes.

For `unavailable`, check the primary, scope, permissions and complete reply.
For `clockReversed`, Redis time precedes the reference sample or a previous
successful read. Check that both use the same primary and that the host
clock is stable. Even a 1 ms reversal invalidates the observation.
For `wrongType`, `tooLarge`, `invalidText` or `invalidJSON`, check the stored
representation and limit. For `mismatch`, inspect the fixture and expected
inputs. For `invalidTTL`, check the clock samples and units. A
`changedExpiry` after a GET suggests the deadline moved. Compare the
[portable cases](../../spec/redis-records.json) without logging keys or values.

<a id="wait"></a>
## Wait for the submitted report and reuse its ID

Run [P84](../../acceptance/redis/features/reports.feature) with the same
`NewRecords` registration. Submit a held report with two payments. Save the
ID from the 202 as `reportId`. Confirm absence while the worker is held.

```gherkin
    And the Redis record "reportResult" for "reportId" should be absent within "3s"
```

Add the third payment. Check absence again immediately. Release once and
wait for the original count of two and original ID. The fixture uses the
submission ID and an independent count. The 204 remains selected.

```gherkin
    When I send an HTTP request to "PUT /reports/${reportId}"
    Then the HTTP response status should be 204
    And the Redis record "reportResult" for "reportId" should match "redis/report.json" within "3s"
    And I save the Redis record "reportResult" for "reportId" field "$.id" as "cachedReportId"
    And the HTTP response status should be 204
```

The cache can become visible before the worker publishes its final HTTP
status. P84 polls the original Location separately, then uses the captured
ID to retrieve the same report. The last check verifies presence and expiry.

```gherkin
    When I send an HTTP request to "GET /reports/${cachedReportId}"
    Then the HTTP response status should be 200
    And the HTTP response body should match "redis/report.json"
    And the Redis record "reportResult" for "reportId" should be present within "3s"
```

Wait for absence while a valid value is present, for presence while a key
is missing, or for a match while missing or different. A malformed value,
wrong type, invalid expiry or lost connection stops the wait. The normal
TTL rules still apply. Only successful checks update the expiry history.
Capture after presence or a match, with the same name, binding and resolved
key. Use `$` for an entire text value or [select one node](persistence.md#observations)
in JSON. An absence leaves nothing to capture.

The runner uses separate fixture keys to simulate a stale ID, a recomputed
count of three and a missing result. Each wait must time out without a
capture. Even on failure, the harness checks one submission, one release,
three payments and three calls to each dependency.

<a id="register"></a>
## Register the assertion in Go

For the v0.9.0 candidate, keep `revision` set to
`46e9572e95995bff199ea9927f08d24c8ee2035e` in the [quickstart module](getting-started.md#consumer).
Use this commit for the example, CLI, library and extension.
These commands check the registered forms without connecting to Redis.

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
   [service tests](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/internal/payments/redis_replay_test.go)
   count write attempts because an unchanged entry can hide a rejected second write.

<a id="record"></a>
## Understand the temporary entry

The [Playground fixture](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/en/redis.md#configuration)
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

The [Playground reservation](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/en/index.md#lifecycle)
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
