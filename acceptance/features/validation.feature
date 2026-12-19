@needs-validation
Feature: Validate the request before contacting dependencies

  Background:
    Given I generate a UUID as "customerId"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled

  @P05
  Scenario: Reject a zero amount
    Given I start observing HTTP provider "bank"
    When I send an HTTP request to "create-payment" with body
      """json
      {"customerId":"${customerId}","amount":0,"currency":"BRL"}
      """
    Then the HTTP response status should be 400
    And the HTTP response field "$.code" should equal "INVALID_AMOUNT"
    And the HTTP provider "bank" should have received no requests
    And the HTTP mock "get-customer" should not have been called
    And the HTTP mock "authorize-payment" should not have been called

  @P06
  Scenario: Require a correlation ID
    Given I remove the HTTP request header "X-Correlation-ID"
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 400
    And the HTTP response field "$.code" should equal "MISSING_CORRELATION_ID"
    And the HTTP mock "get-customer" should not have been called

  @P07
  Scenario: Challenge a caller without credentials
    Given I remove the HTTP request header "Authorization"
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 401
    And the HTTP response header "WWW-Authenticate" should equal "Bearer"
    And the HTTP mock "get-customer" should not have been called
    And the HTTP mock "authorize-payment" should not have been called
