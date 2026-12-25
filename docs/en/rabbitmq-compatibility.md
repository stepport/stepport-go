<a id="overview"></a>
# RabbitMQ compatibility with StepPort Go v0.7.0

The optional extension is suitable for a trial in an isolated Go suite.
Start with [one observer](rabbitmq-adoption.md#observe). Add a command
only when the test can confirm the effect independently. Keep existing
HTTP and storage suites on their current profiles.

<a id="inputs"></a>
## Identify the inputs

- The [v0.7.0 tag](https://github.com/stepport/stepport-go/releases/tag/v0.7.0)
  resolves to `81f4cebcea5b3ffc4d541f1685d1c303df33a3ee`.
- All four live runners build Playground
  [`4b892b40162337d4649e880e1848f143f444e2dc`](https://github.com/stepport/stepport-playground/commit/4b892b40162337d4649e880e1848f143f444e2dc/checks)
  from the [shared revision](../../scripts/run_payment.py). Compare the
  [independent checks](https://github.com/stepport/stepport-playground/actions/runs/51858949573/job/160329147966)
  with the [service instructions](https://github.com/stepport/stepport-playground/blob/4b892b40162337d4649e880e1848f143f444e2dc/docs/en/rabbitmq-run.md).
- The local review used Go 1.26.12, Python 3.12.14, Docker Compose v2.40.3,
  Godog v0.16.0 and amqp091-go v1.17.0. The two messaging profiles use
  `rabbitmq:4.4.2-alpine@sha256:7238c0fb55d0f18f338b675113e8d09222a2bf9749cd3bccc74e88a8fae99151`.
  Payment mocks use `wiremock/wiremock:3.13.2-3@sha256:0d4ecb3e4dc8213fd7a4d37d6a78f6e6b553a6d2e15bd51b0999781282ac61b3`.
- Before startup the [runner](../../scripts/run_rabbitmq.py) checks the
  broker digest, HTTP contracts and examples, [message envelopes](../../spec/rabbitmq-review.json)
  and [redelivery](../../acceptance/fixtures/rabbitmq/redelivered.json).
  The [grammar](../../spec/rabbitmq.json) describes the five optional steps.

<a id="compare"></a>
## Reproduce the comparison

Use a full clone with the tag. Start in the repository root with the
[contributor tools](../../CONTRIBUTING.md) installed. The first two
commands use loopback and may fetch dependencies. They need no Docker.
The remaining commands create disposable Compose projects.

```sh
python3 -B scripts/compare_messaging.py
python3 -B scripts/check_consumer.py
python3 -B scripts/run_payment.py
python3 -B scripts/run_postgresql.py
python3 -B scripts/run_redis.py
python3 -B scripts/run_rabbitmq.py
python3 -B scripts/run_rabbitmq.py
```

| Check | Evidence required |
|---|---|
| [Release comparison](../../scripts/compare_messaging.py) | Identical earlier features and grammar. Compare 28 results covering the public documentation of core, HTTP, PostgreSQL and Redis, step lists, plain and guided snippets, strict checks, successful and failing HTTP runs, text and JUnit. Ignore only elapsed time in XML. |
| [Clean consumer](../../scripts/check_consumer.py) | Both standalone and existing Godog examples work. The HTTP path and CLI link no AMQP driver. Keep 99 built-ins and 12 optional storage forms. All five messaging forms fit without prefix collisions. The new help explains the selection. Execution in the CLI stays HTTP-only. |
| Existing live suites | Count 75 HTTP scenarios in 76 executions with P01 replay, six Redis and four PostgreSQL scenarios. Only the notification cases require the notification overlay. Recheck every suite when the service revision changes. |
| [Payment messaging](rabbitmq.md#run) | Check P86–P98 on fresh projects, including replay, missing and late events, wrong routing, denied access, loss of confirmation, redelivery and real dead letters. A second reader and independent HTTP state expose missing or extra effects. |
| [Warehouse](rabbitmq-adoption.md#comparison) | Run 14 cases per scope in two simultaneous vhosts. Both approaches must detect wrong correlation, a late duplicate, an unroutable command and a confirmed command without the expected effect. Cancel an observation, reject cross-scope access and check for leftover queues and workers. |

<a id="decision"></a>
## Interpret the results

Review the [framework checks](https://github.com/stepport/stepport-go/issues/167)
and [service checks](https://github.com/stepport/stepport-playground/issues/70)
together. The [CI workflow](../../.github/workflows/go.yml) repeats the
messaging run, including the external module. Inspect the job log for
per-scope times. The two independent service checks took about 147 s and
80 s on the same CI runner. Both recovered a pending delivery after SIGTERM.
Build cache, scheduling and observation windows affect these measurements.

One local warehouse run took 67.7 s including setup and teardown. The two
scopes ran concurrently and completed 14 cases each in 23.91 s and 24.00 s.
The same five trials took 10.66 s and 10.61 s with Godog, 8.51 s and 8.63 s
with the direct client. The direct client rejects a wrong correlation
immediately. The observer waits for a match until the deadline.
See the [JUnit reporting caveat](rabbitmq-adoption.md#troubleshoot).

An empty queue after the test cannot prove that a command took effect.
Use a separate state read. A bounded count covers only its observation
window. Deduplication in the example service ends on restart. Neither
the trials nor the race detector establish production throughput or
exactly-once processing. External feedback on provisioning, choosing a
window and interpreting redacted failures remains open. Use the
[rollback instructions](rabbitmq-adoption.md#rollback) to return to v0.7.0.

Review the [next integration](https://github.com/stepport/stepport-go/issues/16)
separately. Start with a filesystem report and independent checks for
contents, size, digest and partial writes. Review S3 permissions, cost
and cleanup before using any cloud resources. Version selection, tagging
and publication need their own decision.
