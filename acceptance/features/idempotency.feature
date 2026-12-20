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

  @P36
  Scenario: Replay a deleted payment without recreating it
    Then the HTTP response header "Location" should equal "/payments/${paymentId}"
    When I send an HTTP request to "delete-payment"
    Then the HTTP response status should be 204
    Given I set the HTTP request headers
      | name            | value  |
      | Idempotency-Key | ${key} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response header "Location" should equal "/payments/${paymentId}"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
    When I send an HTTP request to "get-payment"
    Then the HTTP response status should be 404
    And the HTTP response field "$.code" should equal "PAYMENT_NOT_FOUND"
