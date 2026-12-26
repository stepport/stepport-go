<a id="overview"></a>
# StepPort Go v0.8.0 release notes (draft)

An authorization can return HTTP 201 and publish two events. A broker
can confirm a refund command while the payment remains unchanged. The
v0.8.0 candidate adds **five optional RabbitMQ steps** to test delivery
and check what the consumer did. The 99 built-in steps and 12 optional
Redis and PostgreSQL forms remain available.

[Install the candidate](getting-started.md#consumer) from the integrated
[commit a426e6f](https://github.com/stepport/stepport-go/commit/a426e6f0570206160c17eca472c60d5e7cfd695a).
The latest published version is [v0.7.0](https://github.com/stepport/stepport-go/releases/tag/v0.7.0).
Follow [#174](https://github.com/stepport/stepport-go/issues/174) for release checks.

<a id="changes"></a>
## What changed since v0.7.0

| Phase | What to try |
|---|---|
| 1. Contracts and isolation | Compare the [portable envelopes](rabbitmq.md#future). An AMQP property and a typed header can have the same name and different values. Give each run its own virtual host. |
| 2. Observation | In [P86](rabbitmq.md#observe), start an observer on its own queue before sending the HTTP request. Match the route, metadata and JSON body on a single delivery. An independent subscriber checks the application route. |
| 3. Counts and captures | [P87–P91](rabbitmq.md#replay) check replay, concurrent requests and absence. Count through the whole window and reuse a verified payment ID in a GET. |
| 4. Commands and consumer effects | [P92–P98](rabbitmq.md#refunds) distinguish a repeated send from broker redelivery. Check attempts, state changes and [dead letters](rabbitmq.md#deaths) independently. |
| 5. Authoring and adoption | [Find steps](steps.md#messaging), [export snippets](snippets.md#messaging) and [check features](check.md#messaging) offline. Try the [warehouse example](rabbitmq-adoption.md) in a separate Go module and compare it with a direct AMQP client. |

<a id="steps"></a>
## Choose the evidence to collect

| Step ID | What it establishes |
|---|---|
| `rabbitmq.observe` | The named observer has bound an exclusive queue and started consuming. |
| `rabbitmq.match` | At least one event matched the fixture within the receipt deadline. |
| `rabbitmq.count` | The primary route had the expected number of deliveries in a window starting at observer readiness. |
| `rabbitmq.capture` | One non-null field was saved from a uniquely selected delivery without another read. |
| `rabbitmq.send` | An explicit command was routed and confirmed. Verify processing separately. |

In [P86](../../acceptance/rabbitmq/features/payment.feature), the observer
is ready before the payment is created. After checking the HTTP response
and both downstream calls, the scenario checks for late duplicates.

```gherkin
    And the RabbitMQ observer "authorizations" should receive an event matching "rabbitmq/authorized.json" within "2s"
    And the RabbitMQ observer "authorizations" delivery count over "2s" should equal 1
    And I save the RabbitMQ observer "authorizations" field "$.body.paymentId" as "eventPaymentId"
```

The receipt deadline starts at the match step. The [count window](rabbitmq.md#count)
includes time spent on HTTP and excludes its end instant. A disconnected
observer cannot establish absence. A count of one selects the sole
delivery in that window without checking its fields. To reuse a field
from the matched event, [capture it](rabbitmq.md#capture) immediately
after a unique match, as in the [refund background](../../acceptance/rabbitmq/features/refund.feature).

<a id="preview"></a>
## Check all 23 optional scenarios without Docker

After the [POSIX quickstart](getting-started.md#consumer), keep the same
shell with `repo`, `consumer` and `revision` set. Start without `STEPPORT_`
overrides. The loopback settings satisfy the HTTP configuration. These
commands send no requests and need no database or broker credentials.

```sh
(
  set -e
  cd "$repo"
  preview=$(mktemp -d)
  git archive "$revision" acceptance | tar -xf - -C "$preview"
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  cli="$consumer/bin/stepport"
  "$cli" steps --catalogue rabbitmq --family messaging
  "$cli" steps --catalogue rabbitmq --id rabbitmq.send
  "$cli" snippets --catalogue rabbitmq,redis,postgresql --guided > "$preview/optional.code-snippets"
  for owner in redis postgresql rabbitmq
  do
    cd "$preview/acceptance/$owner"
    "$cli" check --catalogue "$owner" --strict features
  done
)
```

Expect six Redis scenarios (173 steps), four PostgreSQL scenarios
(98 steps) and 13 RabbitMQ scenarios (382 steps). The guided export has
118 entries, including two feature starters. A `deferred:` warning keeps
exit code zero on a successful check. Registration, permissions, actual
deliveries and consumer effects still require a live Go suite.

Run [HTTP](payments.md#run), [Redis](redis.md#run), [PostgreSQL](postgresql.md#run)
and [RabbitMQ](rabbitmq.md#run) separately. All four use the same
[Playground revision](https://github.com/stepport/stepport-playground/commit/4b892b40162337d4649e880e1848f143f444e2dc).
The HTTP suite covers 75 scenarios plus one P01 replay. The messaging
runner includes the [warehouse trials](rabbitmq-adoption.md#live).

<a id="compatibility"></a>
## Upgrade from v0.7.0

- Use Go 1.26.12 or a newer 1.26 patch and the same revision for the
  example, CLI, library and extensions. Godog stays at v0.16.0. The module
  adds `github.com/rabbitmq/amqp091-go` v1.17.0. The core, CLI and HTTP
  example do not link that driver. Existing storage registrations and
  features need no changes. `stepport run` still executes only built-ins.
- Start with [`rabbitmq.New`](rabbitmq.md#registration), `Config` and
  `Binding` for read-only observation. For commands use
  [`rabbitmq.NewPublisher`](rabbitmq.md#send), `PublisherConfig` and
  `Destination`. Use `Publisher.WithObserver` for both capabilities in
  one registration. Check for conflicts with custom Godog steps.
- Provision exchanges, application queues and permissions outside the
  feature. Keep separate observer and publisher credentials in the
  environment. Bound waits, cleanup, delivery history and message sizes.
  A mandatory return means the command had no route. A lost confirmation
  after dispatch leaves the outcome unknown. The sender never retries
  automatically. Verify the business effect before deciding to retry.
- Tools can read [`spec.RabbitMQCatalogue()`](../../spec/rabbitmq.go)
  and the [list of optional catalogues](../../spec/optional-catalogues.json).
  Keep `step` and `additionalSteps` together in the [grammar](../../spec/rabbitmq.json).
  `spec.StorageCatalogue` still covers only Redis and PostgreSQL.
- The example service keeps deduplication state in memory. Its guarantees
  end on restart. For canceled scenarios, check the runner exit code and
  individual JUnit failures. Godog v0.16.0 can undercount them in the
  [reported totals](rabbitmq-adoption.md#troubleshoot). Review the
  [compatibility evidence](rabbitmq-compatibility.md) before adoption.

<a id="rollback"></a>
## Return to v0.7.0

Restore the previous features, fixtures, module files, registrations,
scripts and editor settings together. Remove RabbitMQ imports, credentials
and catalogue selection. Redis and PostgreSQL remain available. Rehearse
the rollback in the temporary HTTP module from the quickstart.

```sh
cd "$consumer"
revision=v0.7.0
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$consumer/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check
```

Both the CLI and module should report `v0.7.0`. Expect both Go tests to
pass and the CLI to print `Checked 1 scenario, 3 steps.` Rolling back the
library leaves service data and broker resources in place. Clean up the
[test profile](rabbitmq-adoption.md#live) separately.
