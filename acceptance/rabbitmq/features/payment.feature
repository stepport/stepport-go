@needs-rabbitmq
Feature: Verify payment events independently of the HTTP response

  @P86
  Scenario: Receive the first authorization with its original trace and payment ID
    Given I generate a UUID as "customerId"
    And I generate a UUID as "key"
    And I generate a UUID as "trace"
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
    And the HTTP response header "X-Correlation-ID" should equal "${trace}"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
    And the RabbitMQ observer "authorizations" should receive an event matching "rabbitmq/authorized.json" within "2s"
    And the RabbitMQ observer "authorizations" delivery count over "2s" should equal 1
    And I save the RabbitMQ observer "authorizations" field "$.body.paymentId" as "eventPaymentId"
    When I send an HTTP request to "get-event-payment"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response body should match "responses/payment-created.json"
