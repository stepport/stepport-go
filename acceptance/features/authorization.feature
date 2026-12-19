@needs-authorization
Feature: Payment authorization

  Background:
    Given I generate a UUID as "customerId"

  @P01
  Scenario: Successfully authorize a payment
    Given the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/payment-created.json"
    And I save the HTTP response field "$.id" as "paymentId"
    And the HTTP mock "authorize-payment" should have been called once

  @P02
  Scenario: Record a bank decline as a payment decision
    Given the HTTP mock "get-customer" is enabled
    And the HTTP mock "decline-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "DECLINED"
    And I save the HTTP response field "$.id" as "paymentId"
    And the HTTP mock "decline-payment" should have been called once

  @P03
  Scenario: Reject an unknown customer before contacting the bank
    Given the HTTP mock "unknown-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 422
    And the HTTP response field "$.code" should equal "CUSTOMER_NOT_FOUND"
    And the HTTP mock "authorize-payment" should not have been called

  @P04
  Scenario: Forward the correlation ID and customer identity to the bank
    Given I generate a UUID as "traceId"
    And I start observing HTTP provider "bank"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    And I set the HTTP request headers
      | name             | value      |
      | X-Correlation-ID | ${traceId} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response header "X-Correlation-ID" should equal "${traceId}"
    And the HTTP mock "authorize-payment" should have been called once
    And the HTTP mock "authorize-payment" request header "X-Correlation-ID" should equal "${traceId}"
    And the HTTP mock "authorize-payment" request field "$.customerId" should equal "${customerId}"
    And the HTTP provider "bank" should have no unmatched requests
    And the HTTP provider "bank" should have served only HTTP mock "authorize-payment"
