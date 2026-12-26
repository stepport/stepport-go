<a id="overview"></a>
# Review the persistence contract

A successful payment can still leave two creation rows or renew a key
that should expire. Use [P30](postgresql.md#replay), [P31](redis.md#replay)
and the [report cache in P78–P81](redis.md#records) in this checkout.
Check [mixed histories and typed values in P82–P83](postgresql.md#rows).
Wait for [a cached report in P84](redis.md#wait) or [a complete result in P85](postgresql.md#wait)
and use a verified ID in a later HTTP request. The
[v0.8.0 candidate](getting-started.md#consumer) keeps all 12 storage forms
from [v0.7.0](https://github.com/stepport/stepport-go/releases/tag/v0.7.0).
Use the [adoption guide](persistence-adoption.md) to check the examples offline
and run them with the registered readers.

<a id="compatibility"></a>
## Keep existing suites working

| Available in v0.6.0 | Evidence after a payment and its replay |
|---|---|
| [P30](../../spec/postgresql.json) · `postgresql.row` | Read by customer after each 201. Expect one identical row with the original payment and customer IDs, 1250 BRL cents and `AUTHORIZED`. No row means `missing`, a second means `duplicate` and an incorrect or null field means `mismatch`. |
| [P31](../../spec/redis.json) · `redis.record` | Read the exact replay key on the primary. The original payment UUID and absolute expiry stay unchanged. Keep the initial 60-second lifetime check and the [existing failure categories](redis.md#read). |

Each pair uses the same idempotency key and a fresh correlation ID per
request. Check the responses and the single customer lookup and bank call
independently. Run the profiles separately. The default Playground keeps
payments in memory and rejects simultaneous PostgreSQL and Redis profiles.

Preserve `postgresql.New(readerURL, queries...)`, `redis.New(cfg)`, the
field types and order of `postgresql.Query` and `redis.Config` (including
positional literals), IDs, argument shapes, fixtures and error categories.
Keep each existing check a single read with a one-second budget and any
earlier caller deadline. Discard partial data on cancellation or failure.
Keep the [PostgreSQL close deadline](postgresql.md#verification) separate.

<a id="registration"></a>
## Register named checks

Register each optional extension once per Go suite. A single registration
owns several distinct, case-sensitive names. Validate definitions offline.
Add new options through separate definitions so old literals keep compiling.
Keep provider clients out of the core, the HTTP-only suite and the default
CLI. The 99 built-in patterns remain available without a database.

| Owner | What it supplies |
|---|---|
| Suite | Reader connection and credentials, per-run scope, typed bindings, supported representations and limits on time, bytes and rows. For Redis, build one exact key within that scope and declare text or JSON and the expiry policy. For PostgreSQL, bind values to a fixed parameterized SELECT and declare column names, types and nullability. |
| Scenario | Choose a registered name, supply typed values or scenario variables, an expectation, an optional wait budget and any capture selector. Never supply connection strings, key patterns, Redis commands, SQL or column expressions. |

Reject duplicate definitions, unknown names, out-of-scope keys and invalid
bindings before connecting. Use scoped readers. Allow no scans or writes.
A missing record, empty string, JSON null, SQL NULL and absent field have
different meanings. Reject malformed JSON and wrong types. Compare exact
numbers without converting them to floating point.

<a id="examples"></a>
## Compare the service examples

Coordinate these observations with the [independent Playground checks](https://github.com/stepport/stepport-playground/issues/55).
The application owns all mutations. Determine expected content from the
inputs and the original HTTP identities, independently of the reader.

| Action | Required evidence | Failure control |
|---|---|---|
| Submit a held report with two live payments | Save the opaque ID from the 202. The exact key `playground:<runId>:reports:<reportId>` is absent while held. | A denied read cannot establish absence. |
| Add a payment and release once | Compare the completed JSON string structurally with `{"id":"<reportId>","status":"COMPLETED","count":2}`. The ID comes from submission. | A count of three would reflect release time. A later GET must leave the absolute expiry unchanged. |
| Submit zero cents with key A | Expect 400 and an empty result for a fresh customer, with no downstream calls. | A failed or incomplete query cannot establish zero rows. |
| Submit 1250 BRL cents with A, then 9999 with B for the same customer | Read one creation, then two distinct IDs. Both return 201. Expect `AUTHORIZED` and `DECLINED`, respectively. | Two approvals or a repeated first row have the correct count and the wrong content. |
| Repeat A with 1250, then reuse A with 9999 | Expect the original 201 and then 409. Keep exactly the same two rows, two lookups and two bank calls in total. | Filtering by returned IDs or limiting the result can hide another creation. |

For the report profile, register a positive lifetime in whole
seconds, for example 120. The worker confirms one atomic write with expiry
before publishing success. Measure Redis time just before release and in
the first coherent read of value, expiry and server time. The absolute
expiry must be in the future and between those two samples plus the
lifetime, inclusive. Compare later reads to the first successful deadline
for that scenario, registration and exact key. A failed observation cannot
set or refresh the baseline.

Failed jobs and cancellation before dispatch produce no cache write.
A rejected write preserves any previous value. A lost acknowledgement
or cancellation after dispatch can leave zero or one new result. Likewise
a confirmed SQL rollback adds no row, while a lost commit acknowledgement
may leave one. Fail on uncertainty and inspect independently before teardown.
Do not resubmit the operation.

For PostgreSQL, read the entire result by customer. Validate the declared
columns even for zero rows. Compare by position with `ORDER BY amount, id`
or explicitly ignore row order while preserving duplicate counts. Reject
overflow and late stream errors even after a matching prefix.

<a id="observations"></a>
## Wait and capture safely

1. Read once by default. For an explicit [bounded wait](assertions.md#wait),
   repeat only a pending difference such as a missing result after release.
   Honor one deadline across attempts, including connection and reading.
   Stop on cancellation, denial, corruption or an incomplete reply. Never
   repeat a POST, release or payment inside the wait. An observation proves
   absence at that instant only.
2. Capture from the same complete, validated snapshot. Require one selected
   value. Reject ambiguous rows, positions in unordered results and stale
   snapshots. Copy the typed value as literal data into the scenario only
   after success. A failed selection leaves the previous variable intact.
   For example, keep the report count as a number or reuse a unique payment
   ID in a later HTTP lookup.
3. Isolate snapshots and captures per scenario. Report the operation name,
   failure category and safe location or timing. Omit raw errors, endpoints,
   credentials, keys, SQL, bindings, IDs and payloads. Close resources on
   every path with bounded cleanup. Preserve the original failure and any
   cleanup failure. Remove only resources owned by the run.

Append `within "3s"` to a named record or complete result assertion.
Use a positive Go duration. The first read starts immediately. Each attempt
has at most one second and shares the remaining deadline for connection,
reading, comparison and cleanup. Earlier caller deadlines win. Only a
complete pending difference permits another attempt after
`assertions.wait.interval` (50 ms by default). Invalid fixtures and
operational or cleanup errors stop the check. The timeout reports elapsed
time, attempts and the last safe difference if available. To prove a
transient change, use a retained history or count writes independently.

Each extension keeps its latest verified snapshot until its next read
starts, even if that read fails, or the scenario ends. A capture selects
exactly one node by [JSONPath](assertions.md) and copies it with
`Scenario.Set`. Missing and multiple selections fail. A stored null
remains present. Captures leave the selected HTTP exchange unchanged.
The [portable examples](../../spec/storage-captures.json) exercise both
readers' snapshot shapes, precision, literal text and invalidation.

<a id="verification"></a>
## Verify the examples offline

From the repository root, run the contract tests with Go 1.26. No Docker,
database credentials or running service are required.

```sh
go test -count=1 -run '^Test(PersistenceReview|PostgreSQLContract|RedisContract)$' .
go test -count=1 ./acceptance/postgresql ./acceptance/redis
go test -count=1 ./internal/storage ./postgresql ./redis
```

The [review cases](../../spec/persistence-review.json) are separate from
the runnable catalogues. Read report samples in order within each synthetic
scenario. `missing: true` represents a confirmed absent key. Require the
matching expiry marker (−2) and server time in the same reply. An omitted
value alone proves nothing. History arrays refer to complete rows by label.
An empty array is a successful empty result. The [offline test](../../persistence_contract_test.go)
checks the examples with the core comparisons, selector and controlled
clock. Only the separate [PostgreSQL](postgresql.md#run) and [Redis](redis.md#run)
runners verify the existing readers against live stores.
