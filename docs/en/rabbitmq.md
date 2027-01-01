<a id="overview"></a>
# Observe events and send RabbitMQ commands in a Go suite

An event can arrive before the HTTP response. Register the optional
[AMQP 0-9-1 extension](../../rabbitmq/rabbitmq.go), start the observer,
then trigger the application once. Use the [observation steps](../../spec/rabbitmq.json)
to check eventual receipt and count deliveries over a full interval.

<a id="registration"></a>
## Register an observer

For the v0.9.0 candidate, keep `revision` set to
`46e9572e95995bff199ea9927f08d24c8ee2035e` in the [quickstart module](getting-started.md#consumer).
Use this commit for the example, CLI, library and extension.
Install the extension and check registration without a broker.

```sh
go get "github.com/stepport/stepport-go/rabbitmq@$revision"
go test -count=1 -v -run '^TestRabbitMQCatalogue$' github.com/stepport/stepport-go/acceptance/rabbitmq
```

Expect `TestRabbitMQCatalogue` to pass. It checks step matching.
Use the [isolated runner](#run) to verify actual deliveries.

Import `github.com/stepport/stepport-go/rabbitmq` in your Go suite.
Use an isolated vhost and a dedicated observer account. Keep its URL
in the suite environment. Never put credentials or queue commands in Gherkin.

```go
suite := stepport.New(stepport.WithConfig("stepport.yaml"))
suite.Use(httpclient.New(), httpmock.New(), rabbitmq.New(rabbitmq.Config{
    URL: os.Getenv("RABBITMQ_OBSERVER_URL"),
    SetupTimeout: 5 * time.Second, CleanupTimeout: 3 * time.Second,
    MaxWait: 10 * time.Second,
    MaxDeliveries: 32, MaxBodyBytes: 64 << 10, MaxTotalBytes: 1 << 20,
}, rabbitmq.Binding{
    Name: "authorizations", Exchange: "payment.events",
    Key: "payment.authorized.v1", AdditionalKeys: []string{"payment.authorized.v2"},
}))
```

The name is case-sensitive. Validation checks names, duplicate bindings,
explicit credentials, limits and timeouts without dialing. Use an `amqp` or
`amqps` URL without query or fragment. The event exchange must be named.
The observer has no publishing step. Restrict broker permissions to
server-named queues and authorized event bindings.

<a id="observe"></a>
## Observe before sending

The [complete P86 scenario](../../acceptance/rabbitmq/features/payment.feature)
sets the trace and idempotency key and enables both HTTP mocks before
these steps. The observer waits for binding and consumer registration
on a dedicated exclusive queue. It retains earlier events while HTTP runs.

```gherkin
Given I start the RabbitMQ observer "authorizations"
When I send an HTTP request to "create-payment" using "requests/payment.json"
Then the HTTP response status should be 201
And I save the HTTP response field "$.id" as "paymentId"
And the RabbitMQ observer "authorizations" should receive an event matching "rabbitmq/authorized.json" within "2s"
```

An exact primary key defines the relevant route. Up to 15 distinct
additional keys make misrouting visible. Traffic on these other routes
cannot satisfy the check. With a wildcard primary binding on a topic
exchange, omit additional keys and check the actual route in the fixture.
An unbound route is indistinguishable from a missing publication.
A test binding alone can make a publication routable. Always check the
application route with an independent subscriber.

The receipt deadline includes rendering and comparison. Earlier caller
deadlines apply. Setup and cleanup each have an independent positive
budget of at most one minute. `MaxWait` caps each receipt or count window at one minute
or less and defaults to 30 seconds. Every delivery, including unrelated
traffic, counts toward the limits of 1–4096 events, 1 byte–16 MiB per body
and up to 64 MiB total including retained metadata. Size the total for
at least one full body and its metadata. These limits apply after AMQP
assembly. The disposable broker also limits messages to 1 MiB.

<a id="select"></a>
## Compare one whole delivery

The [authorization fixture](../../acceptance/fixtures/rabbitmq/authorized.json)
checks the exchange, key, four AMQP properties, typed application headers
and JSON body together. It compares the original HTTP trace and returned
payment ID using [templates](resources.md). A fresh message ID must match
`#{uuid}`. The schema version must be int32. A header cannot replace a
property with the same name. JSON and YAML expectations use the shared
[fixture rules](assertions.md), with exact numbers by default. Missing,
null and string values are distinct. Header wrappers support `longstr`,
`bool`, `void` and integer widths preserved by the client. Unsupported
types or malformed JSON on the primary route fail immediately. Otherwise
the step waits for a whole match and distinguishes silence, unrelated
traffic and mismatches without printing payloads.

For inventory, follow the [warehouse example](rabbitmq-adoption.md#observe).
The [live fixture](../../scripts/testdata/warehouse/fixtures/changed.json)
and [offline tests](../../rabbitmq/match_test.go) exercise the separate
correlation header and exact revision 9007199254740993.

<a id="count"></a>
## Detect missing or duplicate deliveries

P86 also checks the delivery count. Use zero for sustained absence or
an integer up to `MaxDeliveries` for the expected number of copies.

```gherkin
And the RabbitMQ observer "authorizations" delivery count over "2s" should equal 1
```

The count starts at consumer readiness, including deliveries recorded
during the HTTP action. The end is exclusive. The clock measures when the
observer records a copy locally. Publishing, broker queueing and transport
can precede that instant. A later assertion reads the same history and
waits only for the remaining time. Size the window to cover every action
of interest and allow time for delivery.

Count all copies on the primary route, including repeated IDs, changed
traces and malformed bodies. A wildcard includes the entire subscription.
Isolate the route or vhost for each test. Check field expectations with
the separate receipt step, whose own timeout starts when that step runs.
Its match can occur outside the count interval. Neither check resends
a request, publishes or removes a delivery from history.

An excess fails immediately. Success and missing deliveries require a
complete window. The [portable timelines](../../spec/rabbitmq-review.json)
run against the [counter with a virtual clock](../../rabbitmq/count_test.go).

| Arrival times in ms | Expectation | Decision |
|---|---|---|
| 0 | One | Match after 2000 ms if observation stayed healthy |
| 40 and 1999 | One | Fail on the second delivery, even with identical IDs |
| 40 and 2000 | One | Only the first belongs to this interval |
| None | Zero or one | After a complete interval, zero passes and one is missing |
| None before disconnect at 800 | Zero | Incomplete evidence. Absence cannot be proved |

A shorter deadline, cancellation, lost consumer, reconnect gap or history
overflow invalidates a pending observation. Never turn a broken observer
into a successful absence. No claim extends beyond the measured interval.

<a id="capture"></a>
## Save one verified event field

After checking the fixture and counting one delivery, P86 uses the event's
payment ID in [the GET endpoint](../../acceptance/rabbitmq/stepport.yaml).
The lookup checks the ID from the original HTTP response. The AMQP message
ID identifies the event and has a different purpose.

```gherkin
And I save the RabbitMQ observer "authorizations" field "$.body.paymentId" as "eventPaymentId"
When I send an HTTP request to "get-event-payment"
Then the HTTP response status should be 200
And the HTTP response field "$.id" should equal "${paymentId}"
And the HTTP response body should match "responses/payment-created.json"
```

Each observer has its own selection in each scenario. A successful receipt
selects the sole matching delivery in history when the check succeeds. Two
matches establish receipt but leave the selection ambiguous. A successful
count selects the sole primary-route delivery in its window if the count is
one. Counting alone checks no fields. Zero and higher counts cannot supply
a capture. Starting either check clears that observer's previous selection,
even if the new check fails. Losing evidence or ending the scenario clears it
too. Later arrivals cannot replace a frozen delivery.

Capture reads only that immutable copy. It never waits, asks the broker for
another delivery or acknowledges anything. Use [JSONPath](assertions.md#selectors)
on the same envelope as the fixture. For example, `$.properties.correlationId`
selects a string and `$.headers.schemaVersion.value` selects a number.
A whole placeholder preserves the value's type, including booleans and exact
numbers. A successful save replaces the scenario variable. Missing, null,
multiple or unsupported values leave it untouched. See the
[portable cases](../../spec/rabbitmq-capture.json).

<a id="run"></a>
## Run the payment integration

From the repository root, use Go 1.26, Python 3.12 and Docker Compose
with `--wait`. Only the second command needs Docker.

```sh
go test -race ./rabbitmq ./acceptance/rabbitmq
python3 -B scripts/run_rabbitmq.py
```

The [runner](../../scripts/run_rabbitmq.py) builds [Playground b55818b](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/en/rabbitmq-run.md)
from the shared pin. It verifies the image digest and contract, starts
fresh projects with disposable credentials, and removes them on exit.
P86 checks a 201, both downstream calls and an independent copy. Controls
exercise a wrong key, trace or body, failed setup, a disconnected consumer
and a late start. A separate project without either binding must report
a mandatory return. Repeat the command for a second isolated run.

<a id="replay"></a>
## Verify a replay through the end of the window

Run the [payment scenarios](../../acceptance/rabbitmq/features/replay.feature)
with the command above. Each scenario arms a new observer before the first
POST. The [test harness](../../acceptance/rabbitmq/replay_test.go) counts
requests at a loopback proxy. Replaying a POST inside an assertion would
otherwise be invisible in both mock journals.

| Case | HTTP evidence | Customer / bank calls | Deliveries in two seconds |
|---|---|---|---|
| P87 | Creation and replay return 201 with the same ID and their own traces. Changing the amount returns 409. GET by the event's payment ID verifies the original ID. | 1 / 1 | 1 with the original trace |
| P88 | Both concurrent requests return 201 with the same ID. Each echoes its own trace. | 1 / 1 | 1 with the trace seen by both mocks, whichever request won |
| P89 | Two keys yield different payment IDs for one customer. | 2 / 2 | 2, checked separately by ID and trace |
| P90 | 201 with a declined decision | 1 / 1 | 0 |
| P91 | 400 for an invalid amount | 0 / 0 | 0 |

The runner requires each negative control to fail for the expected reason.
Expecting an authorization for a decline reports a missing delivery. A
delivery on the additional route leaves the primary count at zero and
fails the receipt check. After the first match in P87 a test publisher
waits 500 ms and copies the reference delivery. Both an identical copy
and one with a new message ID and trace cause an excess count. Capturing
after counting two payments fails as ambiguous. The separate disconnect
control rejects a zero count after losing the observer. These checks
cover local deliveries inside a bounded interval. They cannot establish
that the service will never publish again.

<a id="future"></a>
## Review the portable examples

The [offline review](../../rabbitmq_contract_test.go) uses recorded
[examples](../../spec/rabbitmq-review.json) without a broker.

```sh
go test -count=1 -run '^TestRabbitMQReview$' .
```

| Example | Required evidence | Failure control |
|---|---|---|
| `authorization` | Match `properties.correlationId` to the original HTTP trace `auth-01`, header `schemaVersion` to int32 1, and the body to the returned payment ID, 1250 BRL cents and `AUTHORIZED`. | A replay trace, int64 header or string amount fails. |
| `refund` | Use the verified `paymentId` in the command body with a fresh message ID and its own trace. | Reusing the event ID or sending to the event exchange fails. |
| `stock` | On `warehouse.events`, the property `correlationId` is `batch-42`. The header with the same name contains `import-8`. | Substituting the header or rounding revision 9007199254740993 fails. |

<a id="send"></a>
## Separate publishing from processing

Enable the [publisher](../../rabbitmq/publisher.go) explicitly. The suite
owns the destination names and routes. Provision queues outside Gherkin.
Give the command account write access only to the required exchange.

```go
publisher := rabbitmq.NewPublisher(rabbitmq.PublisherConfig{
    URL: os.Getenv("RABBITMQ_COMMAND_URL"),
    Timeout: 3 * time.Second, CleanupTimeout: time.Second,
    MaxBodyBytes: 64 << 10,
}, rabbitmq.Destination{
    Name: "refunds", Exchange: "payment.commands", Key: "payment.refund.v1",
})
suite.Use(publisher.WithObserver(observerConfig, authorizations))
```

Pass the observer configuration and binding from [registration](#registration)
to `WithObserver` for a single combined registration. For sending alone
use `suite.Use(publisher)`. The observer alone remains read-only. A command
exchange must have a dot-separated `commands` segment. Observer bindings
exclude these exchanges so they cannot mask a missing command route.
Use an exact routing key and a unique case-sensitive name.

In [P92](../../acceptance/rabbitmq/features/refund.feature), generate
`commandId` and `commandTrace` once and capture `eventPaymentId` from a
verified authorization. Use the [refund fixture](../../acceptance/fixtures/rabbitmq/refund.json)
in an explicit action outside any wait.

```gherkin
When I send a RabbitMQ command to "refunds" using "rabbitmq/refund.json"
```

Provide a JSON or YAML [template](resources.md) with exactly three objects.
Unknown destinations and invalid input fail before connecting.

| Object | Rules after rendering |
|---|---|
| `properties` | Set `contentType` to `application/json`. Supply `messageId`, `correlationId` and `type` as nonblank UTF-8 strings of at most 255 bytes each, without NUL, CR or LF. |
| `headers` | Up to 16 names, matching `[A-Za-z_][A-Za-z0-9_-]{0,62}` excluding `x-` in either case. Use a `type` and a `value` for each. Choose `longstr`, `bool`, `void` with null, or a signed integer of type `int8`, `int16`, `int32` or `int64`. The encoded table limit is 2 KiB. |
| `body` | Only this object becomes the JSON payload. Set `MaxBodyBytes` between 2 bytes and 16 MiB within the broker's limit. |

Each action makes one mandatory publish on a dedicated connection. Rendering,
connection setup and [publisher confirmation](https://www.rabbitmq.com/docs/confirms)
share one timeout. Earlier caller deadlines apply. Cleanup has a separate
budget, even after cancellation. Both budgets must be positive and at most
one minute. A return means unroutable even with a positive confirmation.
A negative confirmation means rejected. Permission denial and cancellation
before dispatch have separate diagnostics. A lost confirmation after dispatch
leaves the outcome unknown. The sender never retries automatically.

Try the inventory reservation in the [portable cases](../../spec/rabbitmq-send.json).
The [broker checks](../../rabbitmq/publisher_acceptance_test.go) interrupt
replies while a separate queue receives the command. Check the consumer's
effect independently even after a successful confirmation.

| Question | Independent check |
|---|---|
| Was the refund applied? | Poll only the HTTP lookup for `REFUNDED`. Check one applied transition in the service's scoped record and no extra customer or bank calls. A confirm alone cannot prove processing. |
| Was the command redelivered? | After the effect, interrupt the worker before acknowledgement. Require one send, two worker attempts for the same ID, the second marked as redelivered, and one transition. Compare with two explicit sends. The observer's own flag describes only its copy. |
| Was an invalid command rejected? | Check zero effects. On the dead-letter exchange, inspect the original identity and the [death entry](https://www.rabbitmq.com/docs/dlx) for `payment.refunds` and reason `rejected`. Its count measures dead-lettering. Verify actual arrival in `payment.refunds.dead` independently through the service fixture. |

<a id="refunds"></a>
## Verify the worker independently

The runner builds a third project for commands, with fresh credentials
for the worker controls. It checks the shared Playground pin against the
[command contract](../../spec/rabbitmq-review.json) and the
[attempt record](../../acceptance/fixtures/rabbitmq/redelivered.json).
Run the [same command](#run) twice. The [acceptance harness](../../acceptance/rabbitmq/commands_test.go)
counts HTTP writes at a loopback proxy. Only GET runs inside a two-second
`Eventually` check. The following HTTP steps verify the response again.

Every case creates one payment and checks exactly one customer and one
bank call. Start with a verified event except for [P94](../../acceptance/rabbitmq/features/ineligible.feature),
whose declined payment has no authorization. Compare the HTTP identity and
status with the command's ordered attempts and applied transition count.

| Case | Expected result in the [scenarios](../../acceptance/rabbitmq/features/refund.feature) |
|---|---|
| P92 | One send, one `APPLIED`, one effect. The same payment becomes `REFUNDED`. A later HTTP refund returns 409 `ALREADY_REFUNDED`. |
| P93 | Two explicit sends with one ID produce `APPLIED` and `DUPLICATE`, both delivery flags false. A changed target produces `ID_CONFLICT`. A new command ID gives `ALREADY_REFUNDED` and zero effects. |
| P94 | The worker reports `NOT_AUTHORIZED` and zero effects. The payment stays `DECLINED`. |
| P95 | Interrupt the worker once between the transition and acknowledgement. One send gives two attempts with one ID, the second flagged as redelivered. Check one effect and zero dead letters over two seconds. |
| P96, P98 | An unsupported version or missing `paymentId` gives `INVALID_COMMAND`. Check zero effects and an unchanged authorization. The independent Playground client also sends invalid JSON. |
| P97 | Requeue once, then reject. Check `RETRY`, `EXHAUSTED`, zero effects and one dead letter. A fresh ID then refunds the same payment. |

The flag is a redelivery hint on the **worker's** copy. Use the controlled
interruption, the send count and the scoped attempt sequence together.
In-memory evidence expires with the instance. A restart loses deduplication
state and the test must start again.

<a id="deaths"></a>
## Check the original and current routes

Bind a dedicated observer to `payment.dead` before sending. Compare its
[delivery](../../acceptance/fixtures/rabbitmq/rejected.json) on
`payment.refund.rejected.v1` with the original command ID, trace and body.
The observer never consumes the service queues. The runner checks their
depth separately. The pinned Playground tests also read the actual
`payment.refunds.dead` queue with a dedicated credential to prove receipt.
A test binding alone can hide a missing application route.

Use the existing receipt step with a fixture that allows extra fields for
other broker metadata. The [projection](../../rabbitmq/death.go) requires
a nonempty `x-death` array with up to 256 tables. It indexes each history
entry by source queue and reason. Require a positive AMQP int64 count,
the original exchange and a nonempty array of routing keys. Duplicate
pairs, malformed entries and incorrect types invalidate the evidence.
The count measures dead-letterings for that pair. It can be one after
two processing attempts. See the [stock example](../../spec/rabbitmq-death.json)
and [tests](../../rabbitmq/death_test.go) with earlier unrelated entries.

If a confirmed publication leaves the payment authorized, check the
worker's health and the destination key. A reference-only route reproduces
this failure. An unbound observer reports no deliveries, a wrong reason
reports a mismatch, and a disconnect invalidates the observation. Other
controls inject an extra effect or a third attempt into a real HTTP
response and require the exact fixture to fail. The runner rejects skipped
or missing controls, checks for private output and removes each project
on success, failure or cancellation.

<a id="compatibility"></a>
## Stop safely and preserve existing suites

Register cleanup after each acquisition, including partial setup. On
success, failure or cancellation, stop workers and close owned resources
in reverse order under a separate finite deadline. Preserve the original
failure alongside cleanup errors. Report only safe names, counts, elapsed
time and failure categories. Omit connection strings, credentials, raw
headers, payloads and captured values from errors, CLI output and JUnit.

The core, default CLI and HTTP-only suites do not import the AMQP client.
The 99 built-ins and 12 [storage forms](persistence.md) remain available.
Select the [RabbitMQ catalogue](steps.md#messaging) for offline authoring.
Use a registered Go suite to [run the example](rabbitmq-adoption.md#live).
See the [compatibility checks and limitations](rabbitmq-compatibility.md).
