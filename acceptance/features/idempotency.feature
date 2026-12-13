@needs-idempotency
Feature: Protect the caller from duplicate charges

  Background:
    Given I generate a UUID as "customerId"
    And I generate a UUID as "key"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    And I set the HTTP request headers
      | name            | value  |
      | Idempotency-Key | ${key} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"

  @P08
  Scenario: Replay the same payment without a second authorization
    Given I set the HTTP request headers
      | name            | value  |
      | Idempotency-Key | ${key} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP mock "authorize-payment" should have been called once

  @P09
  Scenario: Reject reuse of the same key for a different amount
    Given I set the HTTP request headers
      | name            | value  |
      | Idempotency-Key | ${key} |
    When I send an HTTP request to "create-payment" with body
      """json
      {"customerId":"${customerId}","amount":9999,"currency":"BRL"}
      """
    Then the HTTP response status should be 409
    And the HTTP response field "$.code" should equal "IDEMPOTENCY_CONFLICT"
    And the HTTP mock "authorize-payment" should have been called once
