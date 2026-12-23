@needs-rabbitmq
Feature: Verify command processing with the payment API and worker records

  Background:
    Given I generate a UUID as "customerId"
    And I generate a UUID as "key"
    And I generate a UUID as "trace"
    And I generate a UUID as "commandId"
    And I generate a UUID as "commandTrace"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    And I set the HTTP request headers
      | name             | value    |
      | Idempotency-Key  | ${key}   |
      | X-Correlation-ID | ${trace} |
    And I start the RabbitMQ observer "authorizations"
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/payment-created.json"
    And I save the HTTP response field "$.id" as "paymentId"
    And the RabbitMQ observer "authorizations" should receive an event matching "rabbitmq/authorized.json" within "2s"
    And I save the RabbitMQ observer "authorizations" field "$.body.paymentId" as "eventPaymentId"
    And I start observing HTTP provider "customer"
    And I start observing HTTP provider "bank"

  @P92
  Scenario: Refund once through RabbitMQ and reject a subsequent HTTP refund
    When I send a RabbitMQ command to "refunds" using "rabbitmq/refund.json"
    When I send an HTTP request to "get-event-payment"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response field "$.status" should equal "REFUNDED"
    Given I set the HTTP request headers
      | name          | value                                         |
      | Authorization | Bearer ${env.PLAYGROUND_RABBITMQ_TEST_TOKEN} |
    When I send an HTTP request to "get-command"
    Then the HTTP response status should be 200
    And the HTTP response body should match "rabbitmq/applied.json"
    When I send an HTTP request to "refund-payment"
    Then the HTTP response status should be 409
    And the HTTP response field "$.code" should equal "ALREADY_REFUNDED"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
    And the HTTP provider "customer" should have received no requests
    And the HTTP provider "bank" should have received no requests

  @P93
  Scenario: Distinguish an explicit repeat from conflicting and already refunded commands
    When I send a RabbitMQ command to "refunds" using "rabbitmq/refund.json"
    Given I set the HTTP request headers
      | name          | value                                         |
      | Authorization | Bearer ${env.PLAYGROUND_RABBITMQ_TEST_TOKEN} |
    When I send an HTTP request to "get-command"
    Then the HTTP response status should be 200
    And the HTTP response body should match "rabbitmq/applied.json"
    When I send a RabbitMQ command to "refunds" using "rabbitmq/refund.json"
    Given I set the HTTP request headers
      | name          | value                                         |
      | Authorization | Bearer ${env.PLAYGROUND_RABBITMQ_TEST_TOKEN} |
    When I send an HTTP request to "get-command"
    Then the HTTP response status should be 200
    And the HTTP response body should match "rabbitmq/duplicate.json"
    Given I generate a UUID as "otherId"
    When I send a RabbitMQ command to "refunds" using "rabbitmq/conflict.json"
    Given I set the HTTP request headers
      | name          | value                                         |
      | Authorization | Bearer ${env.PLAYGROUND_RABBITMQ_TEST_TOKEN} |
    When I send an HTTP request to "get-command"
    Then the HTTP response status should be 200
    And the HTTP response body should match "rabbitmq/conflicting.json"
    Given I generate a UUID as "commandId"
    When I send a RabbitMQ command to "refunds" using "rabbitmq/refund.json"
    Given I set the HTTP request headers
      | name          | value                                         |
      | Authorization | Bearer ${env.PLAYGROUND_RABBITMQ_TEST_TOKEN} |
    When I send an HTTP request to "get-command"
    Then the HTTP response status should be 200
    And the HTTP response body should match "rabbitmq/already.json"
    When I send an HTTP request to "get-event-payment"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response field "$.status" should equal "REFUNDED"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
    And the HTTP provider "customer" should have received no requests
    And the HTTP provider "bank" should have received no requests

  @P95
  Scenario: Lose the first acknowledgement and reprocess the same delivery
    Given I set the HTTP request headers
      | name          | value                                         |
      | Authorization | Bearer ${env.PLAYGROUND_RABBITMQ_TEST_TOKEN} |
    When I send an HTTP request to "arm-fault" with body
      """json
      {"fault":"redeliver"}
      """
    Then the HTTP response status should be 204
    Given I start the RabbitMQ observer "dead"
    When I send a RabbitMQ command to "refunds" using "rabbitmq/refund.json"
    When I send an HTTP request to "get-event-payment"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response field "$.status" should equal "REFUNDED"
    Given I set the HTTP request headers
      | name          | value                                         |
      | Authorization | Bearer ${env.PLAYGROUND_RABBITMQ_TEST_TOKEN} |
    When I send an HTTP request to "get-command"
    Then the HTTP response status should be 200
    And the HTTP response body should match "rabbitmq/redelivered.json"
    And the RabbitMQ observer "dead" delivery count over "2s" should equal 0
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
    And the HTTP provider "customer" should have received no requests
    And the HTTP provider "bank" should have received no requests

  @P96
  Scenario: Reject an unsupported command version without applying a refund
    Given I start the RabbitMQ observer "dead"
    When I send a RabbitMQ command to "refunds" using "rabbitmq/unsupported.json"
    Then the RabbitMQ observer "dead" should receive an event matching "rabbitmq/rejected-version.json" within "2s"
    Given I set the HTTP request headers
      | name          | value                                         |
      | Authorization | Bearer ${env.PLAYGROUND_RABBITMQ_TEST_TOKEN} |
    When I send an HTTP request to "get-command"
    Then the HTTP response status should be 200
    And the HTTP response body should match "rabbitmq/invalid.json"
    When I send an HTTP request to "get-event-payment"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
    And the HTTP provider "customer" should have received no requests
    And the HTTP provider "bank" should have received no requests

  @P97
  Scenario: Exhaust one retry then process a fresh command on the same worker
    Given I set the HTTP request headers
      | name          | value                                         |
      | Authorization | Bearer ${env.PLAYGROUND_RABBITMQ_TEST_TOKEN} |
    When I send an HTTP request to "arm-fault" with body
      """json
      {"fault":"exhaust"}
      """
    Then the HTTP response status should be 204
    Given I start the RabbitMQ observer "dead"
    When I send a RabbitMQ command to "refunds" using "rabbitmq/refund.json"
    Then the RabbitMQ observer "dead" should receive an event matching "rabbitmq/rejected.json" within "2s"
    Given I set the HTTP request headers
      | name          | value                                         |
      | Authorization | Bearer ${env.PLAYGROUND_RABBITMQ_TEST_TOKEN} |
    When I send an HTTP request to "get-command"
    Then the HTTP response status should be 200
    And the HTTP response body should match "rabbitmq/exhausted.json"
    When I send an HTTP request to "get-event-payment"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    Given I generate a UUID as "commandId"
    When I send a RabbitMQ command to "refunds" using "rabbitmq/refund.json"
    When I send an HTTP request to "get-event-payment"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response field "$.status" should equal "REFUNDED"
    Given I set the HTTP request headers
      | name          | value                                         |
      | Authorization | Bearer ${env.PLAYGROUND_RABBITMQ_TEST_TOKEN} |
    When I send an HTTP request to "get-command"
    Then the HTTP response status should be 200
    And the HTTP response body should match "rabbitmq/applied.json"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
    And the HTTP provider "customer" should have received no requests
    And the HTTP provider "bank" should have received no requests

  @P98
  Scenario: Reject a malformed command body on the configured dead-letter route
    Given I start the RabbitMQ observer "dead"
    When I send a RabbitMQ command to "refunds" using "rabbitmq/malformed.json"
    Then the RabbitMQ observer "dead" should receive an event matching "rabbitmq/rejected-body.json" within "2s"
    Given I set the HTTP request headers
      | name          | value                                         |
      | Authorization | Bearer ${env.PLAYGROUND_RABBITMQ_TEST_TOKEN} |
    When I send an HTTP request to "get-command"
    Then the HTTP response status should be 200
    And the HTTP response body should match "rabbitmq/invalid.json"
    When I send an HTTP request to "get-event-payment"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
    And the HTTP provider "customer" should have received no requests
    And the HTTP provider "bank" should have received no requests
