@needs-rabbitmq
Feature: Count authorizations independently of the HTTP result

  Background:
    Given I generate a UUID as "customerId"
    And I generate a UUID as "key"
    And I generate a UUID as "trace"
    And the HTTP mock "get-customer" is enabled

  @P87
  Scenario: Keep one original event across a replay and a conflict
    Given the HTTP mock "authorize-payment" is enabled
    And the HTTP mock "get-customer" should not have been called
    And the HTTP mock "authorize-payment" should not have been called
    And I set the HTTP request headers
      | name             | value    |
      | Idempotency-Key  | ${key}   |
      | X-Correlation-ID | ${trace} |
    And I start the RabbitMQ observer "authorizations"
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/payment-created.json"
    And the HTTP response header "X-Correlation-ID" should equal "${trace}"
    And I save the HTTP response field "$.id" as "paymentId"
    Given I generate a UUID as "replayTrace"
    And I set the HTTP request headers
      | name             | value          |
      | Idempotency-Key  | ${key}         |
      | X-Correlation-ID | ${replayTrace} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/payment-created.json"
    And the HTTP response header "X-Correlation-ID" should equal "${replayTrace}"
    And the HTTP response field "$.id" should equal "${paymentId}"
    Given I set the HTTP request headers
      | name             | value    |
      | Idempotency-Key  | ${key}   |
      | X-Correlation-ID | conflict |
    When I send an HTTP request to "create-payment" with body
      """json
      {"customerId":"${customerId}","amount":9999,"currency":"BRL"}
      """
    Then the HTTP response status should be 409
    And the HTTP response field "$.code" should equal "IDEMPOTENCY_CONFLICT"
    And the HTTP response header "X-Correlation-ID" should equal "conflict"
    And the RabbitMQ observer "authorizations" should receive an event matching "rabbitmq/authorized.json" within "2s"
    And the RabbitMQ observer "authorizations" delivery count over "2s" should equal 1
    And I save the RabbitMQ observer "authorizations" field "$.body.paymentId" as "eventPaymentId"
    When I send an HTTP request to "get-event-payment"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
    And the HTTP mock "authorize-payment" request header "X-Correlation-ID" should equal "${trace}"

  @P88
  Scenario: Correlate the single event with the winner of two simultaneous submissions
    Given the HTTP mock "authorize-payment" is enabled
    And I start the RabbitMQ observer "authorizations"
    When I send concurrent HTTP requests
      """yaml
      - name: left
        target: create-payment
        file: requests/payment.json
        headers: {Idempotency-Key: "${key}", X-Correlation-ID: left}
      - name: right
        target: create-payment
        file: requests/payment.json
        headers: {Idempotency-Key: "${key}", X-Correlation-ID: right}
      """
    Then the concurrent HTTP responses should have statuses "201,201"
    When I select the HTTP response for "left"
    Then the HTTP response header "X-Correlation-ID" should equal "left"
    And the HTTP response body should match "responses/payment-created.json"
    And I save the HTTP response field "$.id" as "paymentId"
    When I select the HTTP response for "right"
    Then the HTTP response header "X-Correlation-ID" should equal "right"
    And the HTTP response body should match "responses/payment-created.json"
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the RabbitMQ observer "authorizations" delivery count over "2s" should equal 1
    And I save the RabbitMQ observer "authorizations" field "$.body.paymentId" as "eventPaymentId"
    And the HTTP response field "$.id" should equal "${eventPaymentId}"
    And I save the RabbitMQ observer "authorizations" field "$.properties.correlationId" as "trace"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
    And the HTTP mock "get-customer" request header "X-Correlation-ID" should equal "${trace}"
    And the HTTP mock "authorize-payment" request header "X-Correlation-ID" should equal "${trace}"
    And the RabbitMQ observer "authorizations" should receive an event matching "rabbitmq/authorized.json" within "2s"

  @P89
  Scenario: Observe two distinct payments for one customer
    Given the HTTP mock "authorize-payment" is enabled
    And I set the HTTP request headers
      | name             | value    |
      | Idempotency-Key  | ${key}   |
      | X-Correlation-ID | ${trace} |
    And I start the RabbitMQ observer "authorizations"
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"
    And the RabbitMQ observer "authorizations" should receive an event matching "rabbitmq/authorized.json" within "2s"
    And I save the RabbitMQ observer "authorizations" field "$.body.paymentId" as "firstId"
    Given I generate a UUID as "trace"
    And I generate a UUID as "key"
    And I set the HTTP request headers
      | name             | value    |
      | Idempotency-Key  | ${key}   |
      | X-Correlation-ID | ${trace} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"
    And the RabbitMQ observer "authorizations" should receive an event matching "rabbitmq/authorized.json" within "2s"
    And the RabbitMQ observer "authorizations" delivery count over "2s" should equal 2
    And the HTTP mock "get-customer" should have been called 2 times
    And the HTTP mock "authorize-payment" should have been called 2 times

  @P90
  Scenario: Suppress authorization events for a declined payment
    Given the HTTP mock "decline-payment" is enabled
    And I start the RabbitMQ observer "authorizations"
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "DECLINED"
    And the RabbitMQ observer "authorizations" delivery count over "2s" should equal 0
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "decline-payment" should have been called once

  @P91
  Scenario: Reject invalid input without downstream calls or events
    Given the HTTP mock "authorize-payment" is enabled
    And I start the RabbitMQ observer "authorizations"
    When I send an HTTP request to "create-payment" with body
      """json
      {"customerId":"${customerId}","amount":0,"currency":"BRL"}
      """
    Then the HTTP response status should be 400
    And the HTTP response field "$.code" should equal "INVALID_AMOUNT"
    And the RabbitMQ observer "authorizations" delivery count over "2s" should equal 0
    And the HTTP mock "get-customer" should not have been called
    And the HTTP mock "authorize-payment" should not have been called
