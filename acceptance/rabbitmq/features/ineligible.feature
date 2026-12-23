@needs-rabbitmq
Feature: Protect ineligible payments from asynchronous refunds

  @P94
  Scenario: Reject a command for a declined payment
    Given I generate a UUID as "customerId"
    And I generate a UUID as "key"
    And I generate a UUID as "trace"
    And I generate a UUID as "commandId"
    And I generate a UUID as "commandTrace"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "decline-payment" is enabled
    And I set the HTTP request headers
      | name             | value    |
      | Idempotency-Key  | ${key}   |
      | X-Correlation-ID | ${trace} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "DECLINED"
    And I save the HTTP response field "$.id" as "paymentId"
    And I save the HTTP response field "$.id" as "eventPaymentId"
    And I start observing HTTP provider "customer"
    And I start observing HTTP provider "bank"
    Given I start the RabbitMQ observer "dead"
    When I send a RabbitMQ command to "refunds" using "rabbitmq/refund.json"
    Then the RabbitMQ observer "dead" should receive an event matching "rabbitmq/rejected.json" within "2s"
    Given I set the HTTP request headers
      | name          | value                                         |
      | Authorization | Bearer ${env.PLAYGROUND_RABBITMQ_TEST_TOKEN} |
    When I send an HTTP request to "get-command"
    Then the HTTP response status should be 200
    And the HTTP response body should match "rabbitmq/ineligible.json"
    When I send an HTTP request to "get-event-payment"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response field "$.status" should equal "DECLINED"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "decline-payment" should have been called once
    And the HTTP provider "customer" should have received no requests
    And the HTTP provider "bank" should have received no requests
