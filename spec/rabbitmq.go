package spec

import _ "embed"

//go:embed rabbitmq.json
var rabbitMQContract string

// RabbitMQCatalogue returns the portable observation and command grammar.
func RabbitMQCatalogue() string { return rabbitMQContract }
