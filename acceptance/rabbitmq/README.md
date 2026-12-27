# RabbitMQ payment acceptance

Run `python3 -B scripts/run_rabbitmq.py` from the repository root. See the
[English](../../docs/en/rabbitmq.md#run) and [Brazilian Portuguese](../../docs/pt-BR/rabbitmq.md#run)
instructions. [P86](features/payment.feature) uses the [registered steps](../../spec/rabbitmq.json)
and a separate subscriber. [P87–P91](features/replay.feature) exercise replay,
concurrent requests, distinct payments, decline and invalid input. P92–P98
cover [refund commands](features/refund.feature) and
[ineligible payments](features/ineligible.feature).
The [review examples](../../spec/rabbitmq-review.json) also cover future
checks that have no executable grammar yet.

Keep `@needs-rabbitmq` as the only prerequisite. Assign each new scenario
a [payment scenario ID](../../docs/en/design.md#scenario-ids) unique across
all suites.
