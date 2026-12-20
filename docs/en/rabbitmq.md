<a id="overview"></a>
# Review the proposed RabbitMQ contract

Can a second payment event slip through after the first one matches?
Can a broker accept a refund command that the application never processes?
Those questions require different evidence.

This AMQP 0-9-1 proposal adds **no runnable steps**. Review the
[portable examples](../../spec/rabbitmq-review.json) with the existing
Go assertions. From the repository root, run the following offline test.

```sh
go test -count=1 -run '^TestRabbitMQReview$' .
```

The [test](../../rabbitmq_contract_test.go) checks typed comparisons, a
payment ID shared across messages and counts over recorded timelines.
It uses no broker. The [Playground contract](https://github.com/stepport/stepport-playground/issues/64)
defines independent HTTP and messaging evidence.

<a id="registration"></a>
## Decide what a scenario can do

Register the optional extension once per Go suite. A read-only suite can
observe events without the ability to send commands. Keep registration
independent of the application and the future step wording.

| Owner | Decision |
|---|---|
| Suite | Own the connection settings, scoped credentials, exchange, binding key, payload format, limits and deadlines. Register case-sensitive names. Grant publishing separately for each named destination, with a fixed route and allowed properties and headers. |
| Feature | Select a registered observer or destination. Provide expectations, typed bindings, [fixtures or templates](resources.md) and a bounded interval. Reuse saved values in later steps. |
| Provisioner | Create the isolated virtual host, service queues and routes. Give the observer access only to its own queues and the necessary event bindings. Check application routing independently. |

For example, bind `authorizations` to `payment.events` with key
`payment.authorized.v1`. Only suites that drive a consumer also register
`refunds` for `payment.commands` with key `payment.refund.v1`.
Before opening any connection, reject duplicate definitions, unknown
names, unauthorized sends, invalid budgets and attempts to supply URLs,
credentials, queue commands or arbitrary topology in a feature. Check
dynamic values before dispatch. Only a separately approved test fixture may carry an
unsupported business schema to exercise rejection. All sends must pass
registration and size checks.

Set finite budgets for setup, observation, sending and cleanup. For a
small test, allow 32 deliveries, 64 KiB per body and 1 MiB in total,
including retained metadata. These are example limits. Count all buffered
deliveries against the limits, including unrelated traffic. Fail on overflow
without silently dropping history. Bound decoding and reject invalid JSON.

<a id="observe"></a>
## Start observation before the action

1. Open a dedicated channel and a server-named exclusive queue in the run's
   scope. Bind and start its consumer. Wait for registration to succeed
   before the HTTP action. A successful connection alone is insufficient.
2. Retain immutable copies with monotonic arrival times from readiness.
   Isolate state per scenario and observer. Keep background work away
   from scenario variables. Never consume, purge or acknowledge messages
   from application queues. Never bind an observer to a command route.
3. Trigger the action once. Only inspect snapshots inside [waits](assertions.md#wait).
   Count every delivery in the chosen scope, including repeated IDs and
   arrivals before the HTTP response. Check content separately so a changed
   trace cannot hide an extra delivery. A binding can only reveal traffic
   routed to it. Use independent routing checks for missing routes.

**Eventual receipt** can succeed as soon as one delivery matches. It
cannot establish a final count. For **exact count or absence**, observe
the full interval from readiness, including the start and excluding
the end. The examples use 2000 ms. An earlier caller deadline prevails.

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

<a id="select"></a>
## Verify one delivery and capture a value

Compare the exchange, routing key, AMQP properties, typed application
headers and JSON body on **the same delivery**. In the normalized examples,
only `body` represents the JSON payload. The typed header wrappers describe
AMQP field types. Compare JSON numbers exactly and distinguish missing
fields, null and strings.

| Example | Required evidence | Failure control |
|---|---|---|
| `authorization` | Match `properties.correlationId` to the original HTTP trace `auth-01`, header `schemaVersion` to int32 1, and the body to the returned payment ID, 1250 BRL cents and `AUTHORIZED`. | A replay trace, int64 header or string amount fails. |
| `refund` | Use the verified `paymentId` in the command body with a fresh message ID and its own trace. | Reusing the event ID or sending to the event exchange fails. |
| `stock` | On `warehouse.events`, the property `correlationId` is `batch-42`. The header with the same name contains `import-8`. | Substituting the header or rounding revision 9007199254740993 fails. |

Require exactly one verified delivery and one selected value for capture.
If several deliveries already match when the check succeeds, receipt
is established but nothing is selected. Later arrivals cannot replace a
frozen selection. Use a full-window count to detect those duplicates.
Resolve a property, typed header or [JSON path](assertions.md) from the
frozen copy, without another read. For example, use `$.body.paymentId`
in `GET /payments/{id}` and compare it with the original HTTP result.
Reject ambiguous, missing, null or unsupported values without changing an
existing variable. Clear the selection before each new check on that
observer, on evidence loss and at scenario end. A failed check cannot
reuse a previous match. Saved variables retain their scenario lifetime.

<a id="send"></a>
## Separate publishing from processing

Send once per explicit action. Combine mandatory returns and
[publisher confirms](https://www.rabbitmq.com/docs/confirms) under one
deadline. A return means unroutable even with a positive confirm. Report
a negative confirm separately. Cancellation before dispatch means no send.
A lost confirmation after dispatch leaves an unknown outcome. Never
republish automatically.

| Question | Independent check |
|---|---|
| Was the refund applied? | Poll only the HTTP lookup for `REFUNDED`. Check one applied transition in the service's scoped record and no extra customer or bank calls. A confirm alone cannot prove processing. |
| Was the command redelivered? | After the effect, interrupt the worker before acknowledgement. Require one send, two worker attempts for the same ID, the second marked as redelivered, and one transition. Compare with two explicit sends. The observer's own flag describes only its copy. |
| Was an invalid command rejected? | Check zero effects. On the dead-letter exchange, inspect the original identity and the [death entry](https://www.rabbitmq.com/docs/dlx) for `payment.refunds` and reason `rejected`. Its count measures dead-lettering. Verify actual arrival in `payment.refunds.dead` independently through the service fixture. |

<a id="compatibility"></a>
## Stop safely and preserve existing suites

Register cleanup after each acquisition, including partial setup. On
success, failure or cancellation, stop workers and close owned resources
in reverse order under a separate finite deadline. Preserve the original
failure alongside cleanup errors. Report only safe names, counts, elapsed
time and failure categories. Omit connection strings, credentials, raw
headers, payloads and captured values from errors, CLI output and JUnit.

Keep [v0.7.0](release-notes.md) registrations and public Go types, the 99
built-in steps and the 12 optional [storage forms](persistence.md).
Keep AMQP clients out of the core, HTTP-only suites and default CLI.
The proposal changes no catalogue, snippet, configuration, execution
mode or pinned service revision. The current CLI cannot run these examples.
