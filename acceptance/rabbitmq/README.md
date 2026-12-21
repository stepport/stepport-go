# RabbitMQ payment acceptance

Run `python3 -B scripts/run_rabbitmq.py` from the repository root. See the
[English](../../docs/en/rabbitmq.md#run) and [Brazilian Portuguese](../../docs/pt-BR/rabbitmq.md#run)
instructions. [P86](features/payment.feature) uses the [registered steps](../../spec/rabbitmq.json)
and a separate subscriber. The [review examples](../../spec/rabbitmq-review.json)
also cover future checks that have no executable grammar yet.

Keep `@needs-rabbitmq` as the only prerequisite and assign each new
scenario a unique two-digit ID. Use P87–P98 next and preserve P99 for
empty selections.
