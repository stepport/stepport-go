@needs-redis
Feature: Observe a temporary payment record in Redis

  @P31
  Scenario: Replay a payment without renewing its expiry or calling the bank again
    Given I generate a UUID as "customerId"
    And I generate a UUID as "key"
    And I generate a UUID as "firstTrace"
    And I generate a UUID as "replayTrace"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    And I set the HTTP request headers
      | name             | value         |
      | Idempotency-Key  | ${key}        |
      | X-Correlation-ID | ${firstTrace} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/payment-created.json"
    And I save the HTTP response field "$.id" as "paymentId"
    And the HTTP response header "Location" should equal "/payments/${paymentId}"
    And the HTTP response header "X-Correlation-ID" should equal "${firstTrace}"
    And the Redis record "paymentReplay" for "key" should keep payment "paymentId" and its expiry

    Given I set the HTTP request headers
      | name             | value          |
      | Idempotency-Key  | ${key}         |
      | X-Correlation-ID | ${replayTrace} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/payment-created.json"
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response header "Location" should equal "/payments/${paymentId}"
    And the HTTP response header "X-Correlation-ID" should equal "${replayTrace}"
    And the Redis record "paymentReplay" for "key" should keep payment "paymentId" and its expiry
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
