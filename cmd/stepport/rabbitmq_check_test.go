package main

import (
	"strings"
	"testing"
)

const (
	startObserver = `I start the RabbitMQ observer "stock"`
	matchEvent    = `the RabbitMQ observer "stock" should receive an event matching "event.yml" within "1s"`
	countOne      = `the RabbitMQ observer "stock" delivery count over "1m" should equal 1`
	captureField  = `I save the RabbitMQ observer "stock" field "$.body.sku" as "itemId"`
	sendCommand   = `I send a RabbitMQ command to "ship" using "command.json"`
	commandJSON   = `{
  "properties":{"contentType":"application/json","messageId":"${uuid()}","correlationId":"${env.PRIVATE}","type":"shipment"},
  "headers":{"version":{"type":"int8","value":1}},
  "body":{"sku":"${itemId}"}
 }`
)

func rabbitProject(t *testing.T) {
	t.Helper()
	strictProject(t)
	writeFile(t, "fixtures/command.json", commandJSON)
	writeFile(t, "fixtures/event.yml", "body: {sku: '#{custom}'}")
}

func rabbitFeature(t *testing.T, steps ...string) {
	t.Helper()
	writeFile(t, "stock.feature", "Feature: PRIVATE\n  Scenario: PRIVATE\n    Given "+strings.Join(steps, "\n    And ")+"\n")
}

func TestRabbitMQChecks(t *testing.T) {
	rabbitProject(t)
	for name, doc := range map[string]string{
		"bad.json":    `{"PRIVATE":`,
		"unsafe.json": `{"x":"${PRIVATE[-1]}"}`,
		"matcher.yml": "body: '#{regex:[PRIVATE}'",
		"large.json":  strings.Repeat(" ", 1<<20+1),
	} {
		writeFile(t, "fixtures/"+name, doc)
	}
	for _, tc := range []struct{ step, from, to, want string }{
		{startObserver, "observer", "observeR", "undefined step"},
		{startObserver, "stock", "PRIVATE.invalid", "observer or destination"},
		{sendCommand, "ship", "1PRIVATE", "observer or destination"},
		{sendCommand, "command.json", "../PRIVATE.json", badFixture},
		{sendCommand, "command.json", "bad.json", "valid RabbitMQ fixture"},
		{sendCommand, "command.json", "ok.json", "properties, headers and body"},
		{sendCommand, "command.json", "PRIVATE.txt", "JSON or YAML"},
		{matchEvent, "event.yml", "PRIVATE.yml", badFixture},
		{matchEvent, "event.yml", "unsafe.json", "placeholder"},
		{matchEvent, "event.yml", "matcher.yml", "event fixture matcher"},
		{matchEvent, "event.yml", "large.json", "1 MiB"},
		{matchEvent, "1s", "0s", "positive RabbitMQ duration"},
		{matchEvent, "1s", "${env.PRIVATE}", "positive RabbitMQ duration"},
		{countOne, "1m", "61s", "at most 1m"},
		{countOne, "equal 1", "equal 4097", "0 to 4096"},
		{countOne, "equal 1", "equal 99999999999999999999", "0 to 4096"},
		{captureField, "$.body.sku", "$.body..PRIVATE", "JSONPath selector"},
		{captureField, "$.body.sku", "$[0]", "event envelope"},
		{captureField, "$.body.sku", "$.boddy.PRIVATE", "event envelope"},
		{captureField, "$.body.sku", "$.properties.PRIVATE", "event envelope"},
		{captureField, "itemId", "PRIVATE.key", "top-level scenario key"},
		{sendCommand, sendCommand, sendCommand + "\n      | PRIVATE |", "does not accept a Data Table or Doc String"},
		{startObserver, startObserver, startObserver + "\n      \"\"\"json\n      PRIVATE\n      \"\"\"", "does not accept a Data Table or Doc String"},
	} {
		rabbitFeature(t, startObserver, countOne, strings.Replace(tc.step, tc.from, tc.to, 1))
		for _, args := range [][]string{{"check", "--catalogue", "rabbitmq"}, {"check", "--strict", "--catalogue=rabbitmq"}} {
			strictRun(t, 1, tc.want, append(args, "stock.feature")...)
		}
	}
}

func TestRabbitMQScenarioChecks(t *testing.T) {
	rabbitProject(t)
	check := func(code int, want string) string {
		return strictRun(t, code, want, "check", "--strict", "--catalogue", "rabbitmq", "stock.feature")
	}
	rabbitFeature(t, startObserver, matchEvent, countOne, captureField, sendCommand, `I send an HTTP request to "item"`)
	diag := check(0, "Checked 1 scenario, 6 steps.")
	for _, warning := range []string{"observer binding and live topology", "actual deliveries", "one non-null field", "confirmation and consumer effect"} {
		if !strings.Contains(diag, warning) {
			t.Fatalf("missing warning %q", warning)
		}
	}
	strictRun(t, 1, "undefined step", "check", "--catalogue", "redis", "stock.feature")
	strictRun(t, 1, "undefined step", "run", "stock.feature")
	for _, steps := range [][]string{{matchEvent}, {countOne}, {captureField}, {startObserver, strings.Replace(countOne, "stock", "PRIVATE", 1)},
		{startObserver, countOne, "I generate a UUID as \"itemId\"\n  Scenario: PRIVATE\n    Given " + captureField}} {
		rabbitFeature(t, steps...)
		check(1, "start the named RabbitMQ observer")
	}
	rabbitFeature(t, startObserver, startObserver)
	check(1, "only once")
	for _, n := range []string{"0", "2", "4096"} {
		rabbitFeature(t, startObserver, matchEvent, strings.Replace(countOne, "equal 1", "equal "+n, 1), captureField)
		check(1, "verify a count of one")
	}
	rabbitFeature(t, sendCommand)
	strictRun(t, 0, "deferred:", "check", "--catalogue", "rabbitmq", "stock.feature")
	check(1, "define its scenario value")
	writeFile(t, "fixtures/event.yml", "body: {sku: '${PRIVATE}'}")
	rabbitFeature(t, startObserver, matchEvent)
	check(1, "define its scenario value")
	writeFile(t, "stepport.yaml", strictConfig+"assertions:\n  fixtures:\n    event.yml: {literal: true}\n")
	writeFile(t, "fixtures/event.yml", "body: {sku: '#{regex:[PRIVATE}'}")
	rabbitFeature(t, startObserver, matchEvent, captureField, sendCommand)
	check(0, "Checked 1 scenario, 4 steps.")
}

func TestRabbitMQCaptureSelectors(t *testing.T) {
	c := strictChecker{}
	c.reset()
	for _, path := range []string{
		"$", "$.exchange", "$.routingKey", "$.body", "$.body[0].sku", "$.headers", "$.headers.*.value",
		"$['headers']['x-death'][0].reason", "$.properties", "$.properties.correlationId",
		`$ ["propert\u0069es"] ['type']`, `$['properties'].messageId`, "$.*.sku", "$[*][0]",
	} {
		if issue := c.rabbitMQ("rabbitmq.capture", []string{"stock", path, "value"}); !issue.deferred {
			t.Errorf("rejected %s: %s", path, issue.message)
		}
	}
	for _, path := range []string{"$[*]", "$[0]", "$.exchange.name", "$.properties.*", "$['properties'].type[0]", "$.headers[1]", "$.properties[0]", "$['boddy']"} {
		if issue := c.rabbitMQ("rabbitmq.capture", []string{"stock", path, "value"}); issue.deferred || !strings.Contains(issue.message, "event envelope") {
			t.Errorf("expected envelope error for %s: %s", path, issue.message)
		}
	}
}

func TestRabbitMQCommandChecks(t *testing.T) {
	rabbitProject(t)
	c := strictChecker{root: "fixtures"}
	for _, tc := range []struct{ from, to, want string }{
		{`"body"`, `"exchange"`, "objects only"},
		{`{"sku":"${itemId}"}`, `[]`, "objects only"},
		{`{"sku":"${itemId}"}`, `"${payload()}"`, ""},
		{`{"sku":"${itemId}"}`, `{"amount":1e4097}`, ""},
		{"application/json", "text/plain", "contentType"},
		{"messageId", "PRIVATE", "messageId"},
		{"shipment", strings.Repeat("x", 256), "messageId"},
		{"shipment", `bad\n${env.TYPE}`, "messageId"},
		{"shipment", `${env.TYPE}\u0000`, "messageId"},
		{"shipment", strings.Repeat("é", 128) + "${env.TYPE}", "messageId"},
		{"shipment", strings.Repeat("x", 255) + "${env.TYPE}", ""},
		{"shipment", "${custom()}", ""},
		{"application/json", "text/${env.TYPE}", "contentType"},
		{"application/json", "${env.TYPE}", ""},
		{"application/json", "${env.START}lic${env.MIDDLE}/json", ""},
		{`"version"`, `"X-PRIVATE"`, "typed"},
		{`"version"`, `"PRIVATE.key"`, "typed"},
		{`"version"`, `"${env.HEADER}"`, ""},
		{"version", "X-${env.SUFFIX}", "typed"},
		{"version", "bad.${env.SUFFIX}", "typed"},
		{"version", "1${env.SUFFIX}", "typed"},
		{"version", "${env.PREFIX}.bad", "typed"},
		{"version", "${env.PREFIX}-suffix", ""},
		{"version", "X${env.PREFIX}-suffix", ""},
		{"version", strings.Repeat("a", 64) + "${env.SUFFIX}", "typed"},
		{"version", strings.Repeat("a", 63) + "${env.SUFFIX}", ""},
		{`"type":"int8"`, `"type":"int8","other":1`, "typed"},
		{"int8", "uint8", "typed"},
		{"int8", "bad.${env.TYPE}", "typed"},
		{"int8", "int${env.BITS}", ""},
		{"int8", "${env.TYPE}", ""},
		{"messageId", "bad.${env.PROPERTY}", "messageId"},
		{`"value":1`, `"value":128`, "typed"},
		{`"value":1`, `"value":"1"`, "typed"},
		{`"value":1`, `"value":"${itemId}"`, ""},
		{`"value":1`, `"value":"${env.PRIVATE}"`, "typed"},
		{`"int8","value":1`, `"int64","value":9223372036854775807`, ""},
		{`"int8","value":1`, `"int16","value":-32768`, ""},
		{`"int8","value":1`, `"int32","value":0`, ""},
		{`"int8","value":1`, `"void","value":null`, ""},
		{`"int8","value":1`, `"bool","value":true`, ""},
		{`"int8","value":1`, `"longstr","value":"` + strings.Repeat("x", 2031) + `"`, ""},
		{`"int8","value":1`, `"longstr","value":"` + strings.Repeat("x", 2032) + `"`, "typed"},
	} {
		writeFile(t, "fixtures/command.json", strings.Replace(commandJSON, tc.from, tc.to, 1))
		issue := c.rabbitMQFixture("command.json", true)
		if (issue == "") != (tc.want == "") || !strings.Contains(issue, tc.want) || strings.Contains(issue, "PRIVATE") {
			t.Errorf("replacing %s: got %q, expected %q", tc.from, issue, tc.want)
		}
	}
}
