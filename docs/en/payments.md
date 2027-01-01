<a id="overview"></a>
# Payment scenarios

Start with [P01](../../acceptance/features/authorization.feature). Follow
`create-payment` in the [runnable configuration](../../acceptance/stepport.yaml)
to `POST /payments`. The [request](../../acceptance/fixtures/requests/payment.json)
uses an amount in minor units (1250 means BRL 12.50).
The [response](../../acceptance/fixtures/responses/payment-created.json)
checks the customer, amount and decision while allowing a generated UUID.
The last assertion counts bank calls independently of the response.
The [P30 integration test](postgresql.md#run) combines P01 and P08 to check
for duplicate rows in PostgreSQL. P01–P29 and P32–P77 run without a database.
The [P31 integration test](redis.md#run) checks the payment ID and absolute
expiry in Redis after each request. Its [offline examples](redis.md#verification)
require no Redis server. [P78–P81](redis.md#records) verify the report cache
in a separate Redis project.
[P82 and P83](postgresql.md#rows) check the full history and a typed projection.
[P84](redis.md#wait) and [P85](postgresql.md#wait) reuse verified IDs over HTTP.

<a id="run"></a>
## Run the HTTP acceptance tests

From the repository root, use Go 1.26, Python 3.12, Git and Docker Compose v2
with `--wait`. The [runner](../../scripts/run_payment.py) checks out the
[pinned Playground](https://github.com/stepport/stepport-playground/tree/8a5197b97bb3394c0b74298ebbf43f2807947019),
builds it locally and starts two WireMock 3.13.2-3 instances pinned by digest.
For P14, P15, P39 and P42 it adds a third instance and recreates the Playground with
notifications enabled. It uses temporary loopback ports and removes its stack
at the end.

```sh
python3 scripts/run_payment.py
```

Before starting Compose, the runner uses Go's `-overlay` to run the
[customer-before-bank check](http-observations.md#sequence) against the
pinned handler. It requires the normal flow and a negative control to pass.
It also runs the [loopback bank tests](http-resilience.md#dribble) for a
truncated or stalled decision. The [pending replay check](../../acceptance/testdata/causal/concurrent_test.go)
cancels a duplicate while the bank is blocked and lets an unrelated key finish.
The runner also compares the [local contract](http-semantics.md#contract) and
examples with the pinned service. The checkout stays unchanged. Running
only the external service commands below skips these overlay tests.

If RootlessKit reports a busy loopback port for this project's Playground or
notification mock while enabling notifications, the runner retries that
setup once with a different port. It never replays the base suite.
A second collision, a failed health check or a failed test stops the run.

The runner compares completed Go tests with the scenarios discovered by
Godog. Each scenario must pass in its assigned stage, with one extra run of
P01. A skipped test, missing scenario or unexpected repetition fails the run.
For P25–P27, success means observing the [specified failure](../../spec/diagnostics.json).
The tests check the failing step, diagnostic details and credential masking
independently of the StepPort matchers.

To fetch the same revision from a local clone, append `../stepport-playground`
to the command. For existing services, skip the script and set the actual URLs
and synthetic token below. Use dedicated instances with no other traffic.
Keep the full request journals through cleanup. The bank mock matches any POST to
`/authorizations` while active. Set `BANK_TIMEOUT=500ms` and leave notifications disabled.
Restart your service to discard its payments.

The reference tests compare the service URLs below with any StepPort
destination overrides before contacting the services. Unset conflicting
overrides so that the steps and the independent checks use the same servers.
This check is specific to the acceptance tests.

```sh
unset NOTIFICATION_URL STEPPORT_HTTPCLIENT__BASEURL
unset STEPPORT_HTTPMOCK__PROVIDERS__CUSTOMER__URL STEPPORT_HTTPMOCK__PROVIDERS__BANK__URL
unset STEPPORT_HTTPMOCK__PROVIDERS__NOTIFICATION__URL
export APP_URL=http://127.0.0.1:9090
export CUSTOMER_URL=http://127.0.0.1:9091
export BANK_URL=http://127.0.0.1:9092
export PLAYGROUND_TOKEN=local-example
go test -count=1 -race -v -tags=acceptance -skip '^TestNotifications$' ./acceptance
```

The [test](../../acceptance/authorization_test.go) runs P01 twice and exercises
P02–P13, P16–P24, P26, P28, P32–P38, P40–P41, P44–P48, P60 and P63–P67. Independent GET requests check stored
decisions, updates, refunds, deletion and the absence of duplicates. Both
journals verify the customer, amount, correlation ID and call counts.
Transport scenarios must leave both journals unchanged. P26 must report an expected amount
of 1251 and an actual amount of 1250 at `$.amount`. Each run removes only the mappings
it created and their recorded calls, including after failure. The tests
seed unrelated mappings, calls and sequence states and verify they survive.

P04, P05 and P11 start observing the bank before sending the payment.
P04 requires exactly one new request, served by `authorize-payment` with the
expected customer and correlation ID. P05 and P11 require no new requests.
A call to the wrong path fails these checks even if the mock count looks right.

P10 and P11 compare both customer requests with the [lookup fixture](../../acceptance/fixtures/requests/customer-lookup.yaml).
Each must carry the original correlation ID and omit `Authorization` and
`Idempotency-Key`. In P10 the second lookup succeeds after a 503 and the
bank receives one request. In P11 both lookups return 503, so the Playground
returns 503 without creating a payment. Verify the [recorded replies](http-observations.md#order)
for each attempt. P10 also checks the media type and the
[returned customer](../../acceptance/fixtures/responses/customer.json).
P32 simulates a connection closed without a reply. Check the recorded
`emptyResponse` fault, the application's 502 and the absence of a payment.

[P29](../../acceptance/mocks_test.go) sends two probes directly to the
bank's WireMock. Both match `tag=trial`. Only the request with the ordered
values `payment, trial` matches the [probe fixture](../../acceptance/fixtures/requests/bank-probe.yaml)
used to capture `X-Channel` and the numeric amount. Both probes must
precede a third request to the receipt route on the same instance.

[HTTP measurements](http-measurements.md) check the size of both probes
and the bank payload in P20, the delayed retry in P10 and the timeout budget
in P12. P33–P35 distinguish empty, multibyte, delayed and streamed bodies.
A [separate client](../../acceptance/receipt_test.go) checks each profile's
raw bytes, declared length and pauses.

Use `httpclient.New()` and `httpmock.New()` from the module's `httpclient`
and `httpmock` packages with the [suite example](design.md#standalone).
See [request formats](resources.md#formats) for supported inputs.
See the [HTTP client guide](http-client.md) for named responses, redirects
and [assertions](assertions.md). See the [mock guide](http-mock.md)
for routing, inspection and isolation.

<a id="notifications"></a>
## Verify notifications

For external services, first finish the run above. Start the Playground
with its [notification overlay](https://github.com/stepport/stepport-playground/blob/8a5197b97bb3394c0b74298ebbf43f2807947019/docs/en/index.md#notifications).
Keep the other environment variables and update any changed ports.
Run just the [notification tests](../../acceptance/notifications_test.go)
using [notifications.yaml](../../acceptance/notifications.yaml).

```sh
export NOTIFICATION_URL=http://127.0.0.1:9093
go test -count=1 -race -v -tags=acceptance -run '^TestNotifications$' ./acceptance
```

P14 waits for a notification with the payment ID and original correlation ID.
It repeats the payment with the same key and a new correlation ID. Both 201
responses identify the same payment. The first delivery already satisfies the
minimum of one. The exact count stays open for two seconds after replay to
catch late duplicates.

P15 checks a declined payment in two consecutive two-second windows.
It sets a maximum of zero calls, then runs the original silence check.
P39 and P42 check silence after a replayed timeout and a stalled bank reply.
All four scenarios time the final step and check all three request journals,
the payment state and cleanup independently. Without `NOTIFICATION_URL` this group is skipped.

<a id="contract"></a>
## What the Playground needs to provide

The [payment contract](https://github.com/stepport/stepport-playground/issues/2) covers the following outcomes.
Each scenario has a [unique ID](design.md#scenario-ids) such as `@P01`.
Its `@needs-…` tag selects a group below. Read the Background and Given
steps for setup and the Then steps for observable results. Run each
example with fresh storage and mock history. Enable notification delivery
only for P14, P15, P39 and P42.

| Feature | Scenarios and expected outcomes | Playground dependency |
|---|---|---|
| [Authorization](../../acceptance/features/authorization.feature) | P01 authorize, P02 record a decline, P03 reject an unknown customer before charging, P04 forward correlation and identity | [Customer and bank calls](https://github.com/stepport/stepport-playground/issues/4) |
| [Validation](../../acceptance/features/validation.feature) | P05 reject zero, P06 require correlation, P07 challenge missing credentials before calling dependencies | [Input validation](https://github.com/stepport/stepport-playground/issues/4) |
| [Idempotency](../../acceptance/features/idempotency.feature) | P08 replay the original result, P09 reject a changed amount under the same key | [Scoped key storage](https://github.com/stepport/stepport-playground/issues/6) |
| [Resilience](../../acceptance/features/resilience.feature) | P10 recover on retry, P11 stop after two lookups, P12 time out at the bank, P13 reject malformed JSON, P32 detect a closed connection | [Failure handling](https://github.com/stepport/stepport-playground/issues/7) |
| [Notifications](../../acceptance/features/notifications.feature) | P14 deliver once across authorization and replay, P15 observe silence after decline | [Async dispatch](https://github.com/stepport/stepport-playground/issues/7) |
| [Lifecycle](../../acceptance/features/lifecycle.feature) | P16 look up by ID, P17 filter by repeated status, P18 persist an edit, P19 prevent a second refund, P20 delete and confirm absence | [Resource operations](https://github.com/stepport/stepport-playground/issues/6) |
| [Transport](../../acceptance/features/transport.feature) | P21 verify a cookie and its attributes, P22 inspect a redirect, P23 follow it to health, P24 preserve XML text, P28 revisit a timed response | [Test-only routes](https://github.com/stepport/stepport-playground/issues/6) |
| [Receipts](../../acceptance/features/transport.feature) | P33 count bytes on named and empty replies, P34 distinguish late headers from a late body, P35 check a two-part reply | [Delivery profiles](https://github.com/stepport/stepport-playground/issues/29) |
| [Transport resilience](http-resilience.md) | P36–P39 replay and refunds, P40–P43 bank faults and paced replies, P44–P48 transport failures and recovery | [Interrupted receipts](https://github.com/stepport/stepport-playground/issues/30) |
| [Size limits](http-boundaries.md) | Nine generated JSON and XML cases at 64 KiB and one byte either side | The base stack with independent byte checks |
| [Live events](http-streams.md#sse) | P49–P50 read pending before release and resume once without a second authorisation | [Scoped progress](https://github.com/stepport/stepport-playground/issues/31) |
| [Exports](http-streams.md#ndjson) | P51–P54 check ordered records, cancellation, CSV and empty results | [Gated exports](https://github.com/stepport/stepport-playground/issues/32) |
| [Binary receipts](http-downloads.md) | P55–P59 verify ranges, gzip sizes and digests, cancellation and recovery | [Receipt variants](https://github.com/stepport/stepport-playground/issues/33) |
| [Forms](http-forms.md) | P60 compares upload metadata. P61–P62 check raw multipart and URL-encoded bodies at a direct bank mock | [Payment attachments](https://github.com/stepport/stepport-playground/issues/34) |
| [Validators](http-semantics.md#cache) | P63–P64 verify 304, 412, invalid tags and unconditional writes | [Conditional updates](https://github.com/stepport/stepport-playground/issues/35) |
| [Response contracts](http-semantics.md#contract) | P65–P67 negotiate JSON, check 406 and 415, HEAD, OPTIONS and CORS | [Representations](https://github.com/stepport/stepport-playground/issues/36) |
| [Cursor pages](http-pages.md) | P68–P70 check empty, single and multiple pages with filters | [Pagination](https://github.com/stepport/stepport-playground/issues/37) |
| [Report polling](http-reports.md) | P71–P73 follow a single submission to success or failure and release a held report | [Asynchronous jobs](https://github.com/stepport/stepport-playground/issues/38) |
| [Concurrency](http-concurrency.md) | P74–P77 overlap duplicate or conflicting creates, refunds and conditional writes | [Atomic updates](https://github.com/stepport/stepport-playground/issues/35) and [payment storage](https://github.com/stepport/stepport-playground/issues/6) |
| [Diagnostics](../../acceptance/features/diagnostics.feature) | P25 fail before sending, P26 locate a mismatch, P27 hide a token | P25 and P27 use a local receiver. P26 uses [payment creation](https://github.com/stepport/stepport-playground/issues/4). |
| [Mocks](../../acceptance/features/mocks.feature) | P29 select one of two requests and capture its channel and amount | Direct calls to the bank WireMock |
| [PostgreSQL](../../acceptance/postgresql/features/payment.feature) | P30 authorise and replay with one stored row and one bank call | [Optional creation record](https://github.com/stepport/stepport-playground/issues/21) |
| [PostgreSQL results](../../acceptance/postgresql/features/history.feature) | P82 mixed history, P83 exact values, nulls and duplicate rows | [Independent history check](https://github.com/stepport/stepport-playground/issues/58) |
| [Redis](../../acceptance/redis/features/payment.feature) | P31 replay with the original payment ID, unchanged expiry and one bank call | [Optional temporary record](https://github.com/stepport/stepport-playground/issues/25) |
| [Reports in Redis](../../acceptance/redis/features/reports.feature) | P78–P81 submission count, release, failure and unchanged expiry | [Optional report cache](https://github.com/stepport/stepport-playground/issues/56) |
| [Redis wait](../../acceptance/redis/features/reports.feature) | P84 wait for the submitted count and capture the report ID | [Independent timing checks](https://github.com/stepport/stepport-playground/issues/59) |
| [PostgreSQL wait](../../acceptance/postgresql/features/wait.feature) | P85 check the creation, capture the ID and fetch the payment | [Commit before 201](postgresql.md#storage) |
| [S3 reports](../../acceptance/s3/features/reports.feature) | P99–P104 check presence, absence, integrity against submitted payments, [publication before HTTP polling](s3.md#wait) and [HTTP reuse of a captured ID](s3.md#capture) | [Independent report checks](https://github.com/stepport/stepport-playground/issues/79) |
| [Delayed S3 publication](../../acceptance/s3/features/reports.feature) | P105 matches the captured ID to the original 202 and its `Location`. HTTP and S3 show two payments for the released report and three for a new one. A second hold expires without publication. | [Overlapping holds and expiry](https://github.com/stepport/stepport-playground/issues/80) |
| [S3 failure and recovery](s3.md#recovery) | Private controls distinguish a missing key, an existing object and a committed report after a lost response. Verify a new healthy job after each failure. | [Independent fault injection](https://github.com/stepport/stepport-playground/issues/81) |

A decline creates a payment record, so P02 expects 201 with `DECLINED`.
P03 creates nothing. Retry a customer GET once on 503. Do not replay a
bank POST automatically. For P12 set the bank deadline to 500 ms, below
the mock delay of 2 s and the client deadline of 5 s. Require the 504 and
`BANK_TIMEOUT` within 1.5 s, including the customer lookup. Check for late
bank calls independently when the service drains its workers.

<a id="diagnostics"></a>
## Expected failures

Keep `@expected-failure` outside the passing suite. Run
`go test -v ./acceptance` to exercise [P25 and P27](../../acceptance/diagnostics_test.go)
against a local HTTP receiver. A missing fixture must prevent all requests.
The receiver checks that a synthetic token arrives in the header. The test
checks for a 401 mismatch without that token in the report. See the
[expected diagnostics](../../spec/diagnostics.json). Keep credentials out of fixtures.
