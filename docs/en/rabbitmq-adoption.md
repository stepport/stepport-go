<a id="overview"></a>
# Test a stock reservation with RabbitMQ

A warehouse accepts ten units. Did it publish one stock update? Can a
consumer reserve two units of that item? Try the
[warehouse tests](../../scripts/testdata/warehouse) with the CLI and library
from this checkout. The [sample service](../../scripts/testdata/warehouse/warehouse_test.go)
uses HTTP and AMQP directly. It needs no StepPort or Playground code.

For your own module, follow the [v0.9.0 candidate quickstart](getting-started.md#consumer)
and [install the RabbitMQ extension](rabbitmq.md#registration) at the same
commit. [StepPort Go v0.8.0](https://github.com/stepport/stepport-go/releases/tag/v0.8.0)
introduced the five RabbitMQ steps.

<a id="offline"></a>
## Check the features offline

Use a POSIX shell at the repository root, Go 1.26 and no `STEPPORT_`
overrides. Building may fetch Go dependencies. The loopback URL satisfies
the [HTTP configuration](../../scripts/testdata/warehouse/stepport.yaml).
The check sends no requests and needs no broker credentials.

```sh
bin=$(mktemp -d)
go build -o "$bin/stepport" ./cmd/stepport
"$bin/stepport" steps --catalogue rabbitmq --family messaging
"$bin/stepport" snippets --catalogue rabbitmq --guided > "$bin/warehouse.code-snippets"
(
  cd scripts/testdata/warehouse
  WAREHOUSE_URL=http://127.0.0.1:1 "$bin/stepport" check --strict --catalogue rabbitmq
)
```

Expect [five messaging forms](steps.md#messaging) and
`Checked 2 scenarios, 19 steps.` Review each [deferred check](check.md#messaging).
The CLI cannot verify live bindings, credentials or timing. Preview the
[snippets](snippets.md#messaging) before installing them. Execute the
features in Go. `stepport run` accepts built-in steps only.

<a id="observe"></a>
## Start with the observer alone

Follow `observerOnly` in the [Go suite](../../scripts/testdata/warehouse/suite_test.go).
Register `httpclient.New()` and [`rabbitmq.New`](rabbitmq.md#registration).
Bind `stock` to `warehouse.events` with key `stock.changed.v1`.
The test clears the command URL and requires the command step to be
undefined. Read-only describes AMQP access. The scenario still writes over HTTP.

1. In [observe.feature](../../scripts/testdata/warehouse/features/observe.feature),
   generate a batch ID and arm the observer **before** posting the arrival.
   The service can publish before returning 201.
2. Match [changed.json](../../scripts/testdata/warehouse/fixtures/changed.json).
   Compare the batch with the AMQP property `correlationId`. The header
   with that name identifies the importer. Check the zone, the exact int64
   revision 9007199254740993 and the item with ten units in the same delivery.
3. Require one copy over two seconds. Receipt alone can pass before a
   duplicate arrives. The [count](rabbitmq.md#count) covers the primary route
   from observer readiness until the exclusive end, including HTTP time.
   It proves nothing about later traffic. A disconnect invalidates the evidence.

<a id="command"></a>
## Capture the item and verify a consumer

[reserve.feature](../../scripts/testdata/warehouse/features/reserve.feature)
adds a fresh `commandId`. After the match and count of one, save
`$.body.sku` as `item`. A count of two leaves no unique selection.
Register the [publisher](rabbitmq.md#send) with `WithObserver` once.
Map `reservations` to `warehouse.commands` and `stock.reserve.v1` in Go.

Send [reserve.json](../../scripts/testdata/warehouse/fixtures/reserve.json)
once with the captured SKU, quantity two, the batch correlation and a
boolean priority header. After confirmation, GET the reservation by the
new command ID. This read waits up to two seconds for the worker.
Compare the [result](../../scripts/testdata/warehouse/fixtures/reserved.json)
with the original ID and SKU, two reserved units and eight available.
Keep writes outside waits.

<a id="live"></a>
## Run the isolated profile

From the repository root, add Python 3.12 and Docker Compose v2 with
`--wait`. Repeat for a second independent run.

```sh
python3 -B scripts/run_warehouse.py
```

The [runner](../../scripts/run_warehouse.py) copies the example into a
temporary Go module with `GOWORK=off` and a local `replace` for this checkout.
It runs two copies concurrently against a disposable broker on loopback,
each with its own vhost and accounts. The profile creates both direct
exchanges and binds the worker queue `stock.reservations`. Keep the URLs
in the environment and grant each role access only within its vhost.

| Role | Scope |
|---|---|
| `RABBITMQ_OBSERVER_URL` | Declare, bind and consume generated exclusive queues. Read the event exchange for binding. |
| `RABBITMQ_COMMAND_URL` | Write only to the command exchange. `crossScope` verifies denial in the other vhost. |
| `RABBITMQ_APP_URL` | Publish events and consume the worker queue. Only the application uses this account. |

Expect 14 passing cases per scope. `standalone` uses `suite.Run(t)`.
`existing` uses `suite.Register` in the Godog initializer and keeps its
own hooks and JUnit formatter. `cancel` interrupts an active observer.
The suite owns its connections, observers and local HTTP server. After
the tests only the empty worker queue should remain, with no consumers.
The runner removes the project and volumes on exit, including interruption.
After a hard kill, identify the exact `stepport-warehouse-…` project with
`docker compose ls` and use its listed config file with
`docker compose -p PROJECT -f FILE down --volumes`. Remove only that run's
temporary directory and your temporary CLI directory when finished.

<a id="troubleshoot"></a>
## Diagnose four controlled failures

Predict which check should fail, then run the profile. Each control passes
only for the expected failure. Godog must produce one failed JUnit case.
The suite checks the XML in memory. The runner checks CLI and Go output.
Credentials, broker URLs and private fixture markers must stay out of reports.

| Control | Expected evidence | Where to look |
|---|---|---|
| `wrongCorrelation` | `no matching event` despite delivery | Compare the original batch with the property, independently of the header. |
| `lateDuplicate` | `excess deliveries` after a successful match | A second publish copies the ID 250 ms after the match. Inspect the whole window. |
| `unroutable` | `RabbitMQ command unroutable`, zero attempts | The mandatory publication to `stock.unbound.v1` returns. Check the key and binding before sending again. |
| `noEffect` | Confirmed send, one worker attempt, HTTP 404 instead of 200 | The worker acknowledges without reserving. Check the business state before deciding whether to retry. |

An explicit duplicate involves two sends. A redelivery can follow one
send when an unacknowledged message returns to the worker. Check the
worker's flag and attempt history. A dead letter follows a broker routing
decision such as rejection without requeue. Check the original route,
reason and destination. The death count measures dead-letterings.
Use the [payment profile](rabbitmq.md#refunds) to exercise these distinctions.

The separate two-step `cancel` case interrupts a pending zero count.
We also tried canceling the final count in a six-step scenario with
Godog v0.16.0. The runner exited with status 1 and the JUnit case
contained a `<failure>`, yet its status was `passed` and the aggregate
reported zero failures. In CI, check both the runner's exit status and
individual failure elements before trusting the totals.

<a id="comparison"></a>
## Compare with a direct AMQP client

Each run times five Godog trials and [five direct trials](../../scripts/testdata/warehouse/direct_test.go)
per scope. Both paths use the same service, permissions, successful reservation
and four faults above. The direct controls have the prefix `direct`, as in
`directNoEffect`. Any missed fault fails the run.

| Work | Go suite with StepPort | Direct client |
|---|---|---|
| Author the reservation | 13 steps including five messaging steps, three fixtures, two HTTP endpoints and Go registration | Write HTTP calls, envelope comparisons, SKU extraction and the final state check in Go. |
| Manage AMQP | Choose routes, timeouts and evidence limits. The extension manages the observer and mandatory publish. | Declare and bind the queue, consume, acknowledge, budget the count window and reconcile returns with confirms. The sample shares connection and publish helpers with the service. |
| Diagnose faults | Strict fixtures and a receipt deadline. Verify failure categories in JUnit. | The sample compares selected fields, allows extra JSON fields and rejects a wrong first correlation immediately. |

These are reproducible automated trials. Elapsed times include waits and
local scheduling. They measure neither authoring time nor production
throughput. No external developer feedback was collected. Can a new team
provision these permissions independently? Can it choose an adequate
window and diagnose a missing effect from a redacted report?

<a id="rollback"></a>
## Return to v0.7.0

Keep the previous features, fixtures, module files and editor settings
together. Remove RabbitMQ registration, account variables and the
`rabbitmq` catalogue selection. Restore those files and use the
[rollback commands from v0.8.0](https://github.com/stepport/stepport-go/blob/v0.8.0/docs/en/release-notes.md#rollback)
to pin both the CLI and library to `v0.7.0` without a local replacement.
Verify the original HTTP suite and any opted-in storage checks.
The default 99 built-ins and 12 optional storage forms remain available
without a broker.
