# RabbitMQ acceptance scenarios

This directory is reserved for the [proposed RabbitMQ contract](../../docs/en/rabbitmq.md)
([Português](../../docs/pt-BR/rabbitmq.md)). It contains no runnable scenarios.
The [review examples](../../spec/rabbitmq-review.json) are offline test inputs.

When the first implementation is ready, add the versioned grammar, Go
registration and passing examples under `features/` together. Follow the
[design checks](../../docs/en/design.md#optional-grammar)
([Português](../../docs/pt-BR/design.md#optional-grammar)).
Use one `@needs-rabbitmq` prerequisite and one globally unique two-digit
payment ID per scenario. Start at P86. Keep P99 available for empty
selections. Revisit the ID format before exhausting P86–P98.
