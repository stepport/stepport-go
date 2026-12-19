@needs-lifecycle
Feature: Manage an authorized payment

  Background:
    Given I generate a UUID as "customerId"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"

  @P16
  Scenario: Retrieve a payment by its generated ID
    When I send an HTTP request to "get-payment"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response body should match "responses/payment-created.json"

  @P17
  Scenario: Match either value of a repeated status filter in any order
    Given I set the HTTP request query parameters
      | name       | value         |
      | customerId | ${customerId} |
      | status     | DECLINED      |
    When I send an HTTP request to "list-payments"
    Then the HTTP response status should be 200
    And the HTTP response body should match "responses/no-payments.json"
    Given I set the HTTP request query parameters
      | name       | value         |
      | customerId | ${customerId} |
      | status     | DECLINED      |
      | status     | AUTHORIZED    |
    When I send an HTTP request to "list-payments"
    Then the HTTP response status should be 200
    And the HTTP response field "$[0].id" should equal "${paymentId}"
    Given I set the HTTP request query parameters
      | name       | value         |
      | customerId | ${customerId} |
      | status     | AUTHORIZED    |
      | status     | DECLINED      |
    When I send an HTTP request to "list-payments"
    Then the HTTP response status should be 200
    And the HTTP response field "$[0].id" should equal "${paymentId}"

  @P18
  Scenario: Persist an updated description
    When I send an HTTP request to "update-payment" with body
      """json
      {"description":"Order 714"}
      """
    Then the HTTP response status should be 200
    When I send an HTTP request to "get-payment"
    Then the HTTP response field "$.description" should equal "Order 714"

  @P19
  Scenario: Refund an authorized payment only once
    When I send an HTTP request to "refund-payment"
    Then the HTTP response status should be 200
    And the HTTP response field "$.status" should equal "REFUNDED"
    When I send an HTTP request to "refund-payment"
    Then the HTTP response status should be 409
    And the HTTP response field "$.code" should equal "ALREADY_REFUNDED"

  @P20
  Scenario: Remove a payment without returning a body
    Then the HTTP mock "authorize-payment" attempt 1 request body should be at most 84 bytes
    When I send an HTTP request to "delete-payment"
    Then the HTTP response status should be 204
    And the HTTP response body should be empty
    And the HTTP response body should be 0 bytes
    When I send an HTTP request to "get-payment"
    Then the HTTP response status should be 404
