@needs-notifications
Feature: Notify customers after authorization

  Background:
    Given I generate a UUID as "customerId"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "notify-customer" is enabled

  @P14
  Scenario: Deliver one notification even when the authorized payment is replayed
    Given the HTTP mock "authorize-payment" is enabled
    And I generate a UUID as "key"
    And I generate a UUID as "traceId"
    And I generate a UUID as "replayTrace"
    And I set the HTTP request headers
      | name             | value      |
      | Idempotency-Key  | ${key}     |
      | X-Correlation-ID | ${traceId} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    And I save the HTTP response field "$.id" as "paymentId"
    And the HTTP response header "Location" should equal "/payments/${paymentId}"
    And the HTTP response header "X-Correlation-ID" should equal "${traceId}"
    And the HTTP mock "notify-customer" should receive a call within "2s"
    And the HTTP mock "notify-customer" request field "$.paymentId" should equal "${paymentId}"
    And the HTTP mock "notify-customer" request header "X-Correlation-ID" should equal "${traceId}"

    Given I set the HTTP request headers
      | name             | value          |
      | Idempotency-Key  | ${key}         |
      | X-Correlation-ID | ${replayTrace} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response header "Location" should equal "/payments/${paymentId}"
    And the HTTP response header "X-Correlation-ID" should equal "${replayTrace}"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
    And the HTTP mock "notify-customer" call count over "2s" should be at least 1
    And the HTTP mock "notify-customer" call count over "2s" should equal 1

  @P15
  Scenario: Suppress authorization notifications for declined payments
    Given the HTTP mock "decline-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "DECLINED"
    And the HTTP mock "notify-customer" call count over "2s" should be at most 0
    And the HTTP mock "notify-customer" should receive no calls for "2s"

  @P39
  Scenario: Replay a bank timeout without another authorization or notification
    Given the HTTP mock "slow-bank" is enabled
    And I generate a UUID as "key"
    And I generate a UUID as "traceId"
    And I set the HTTP request headers
      | name             | value      |
      | Idempotency-Key  | ${key}     |
      | X-Correlation-ID | ${traceId} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 504
    And the HTTP response field "$.code" should equal "BANK_TIMEOUT"
    And the HTTP response time should be within "1500ms"
    And I set the HTTP request headers
      | name             | value      |
      | Idempotency-Key  | ${key}     |
      | X-Correlation-ID | ${traceId} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 504
    And the HTTP response field "$.code" should equal "BANK_TIMEOUT"
    And the HTTP response time should be within "1500ms"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "slow-bank" should have been called once
    And the HTTP mock "notify-customer" should receive no calls for "2s"

  @P42
  Scenario: Time out while reading a bank decision without retrying or notifying
    Given the HTTP mock "slow-body-bank" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 504
    And the HTTP response field "$.code" should equal "BANK_TIMEOUT"
    And the HTTP response time should be within "1500ms"
    And the HTTP mock "slow-body-bank" should have been called once
    And the HTTP mock "notify-customer" should receive no calls for "2s"
