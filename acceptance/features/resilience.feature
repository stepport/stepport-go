@needs-resilience
Feature: Handle dependency failures without repeating a charge

  Background:
    Given I generate a UUID as "customerId"

  @P10
  Scenario: Recover on the second customer lookup
    Given the HTTP mock "customer-recovers" is enabled
    And the HTTP mock "authorize-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP mock "customer-recovers" should have been called 2 times
    And the HTTP mock "authorize-payment" should have been called once

  @P11
  Scenario: Stop after the customer retry budget is exhausted
    Given the HTTP mock "customer-unavailable" is enabled
    And the HTTP mock "authorize-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 503
    And the HTTP mock "customer-unavailable" should have been called 2 times
    And the HTTP mock "authorize-payment" should not have been called

  @P12
  Scenario: Report a bank timeout with a single authorization attempt
    Given the HTTP mock "get-customer" is enabled
    And the HTTP mock "slow-bank" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 504
    And the HTTP response field "$.code" should equal "BANK_TIMEOUT"
    And the HTTP mock "slow-bank" should have been called once

  @P13
  Scenario: Reject a malformed bank response
    Given the HTTP mock "get-customer" is enabled
    And the HTTP mock "broken-bank" is enabled with response
      """json
      {"status":200,"headers":{"Content-Type":"application/json"},"bodyText":"{"}
      """
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 502
    And the HTTP response field "$.code" should equal "INVALID_BANK_RESPONSE"
    And the HTTP mock "broken-bank" should have been called once
