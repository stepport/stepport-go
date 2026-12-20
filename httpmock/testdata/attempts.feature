Feature: Compare retry expectations on completed calls

  Background:
    Given I generate a UUID as "customerId"

  @recovered
  Scenario: Recover on the second customer lookup
    Given the HTTP mock "customer-recovers" is enabled
    And the HTTP mock "authorize-payment" is enabled
    And I generate a UUID as "traceId"
    And I set the HTTP request headers
      | name             | value      |
      | X-Correlation-ID | ${traceId} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    And the HTTP mock "customer-recovers" should have these completed attempts
      | attempt | status | service min | service max | gap min | gap max |
      | 1       | 503    | 50ms        | 2s          |         |         |
      | 2       | 200    |             |             | 50ms    | 2s      |
    And every request to HTTP mock "customer-recovers" should have header "X-Correlation-ID" equal to "${traceId}"
    And every request to HTTP mock "customer-recovers" should omit header "Authorization"
    And every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"
    And the HTTP mock "customer-recovers" attempt 2 request should match "requests/customer-lookup.yaml"
    And the HTTP mock "customer-recovers" attempt 2 should have recorded header "Content-Type" equal to "application/json"
    And the HTTP mock "customer-recovers" attempt 2 recorded body should match "responses/customer.json"
    And the HTTP mock "authorize-payment" should have been called once

  @exhausted
  Scenario: Stop after the customer retry budget is exhausted
    Given I start observing HTTP provider "bank"
    And the HTTP mock "customer-unavailable" is enabled
    And the HTTP mock "authorize-payment" is enabled
    And I generate a UUID as "traceId"
    And I set the HTTP request headers
      | name             | value      |
      | X-Correlation-ID | ${traceId} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 503
    And the HTTP response field "$.code" should equal "CUSTOMER_UNAVAILABLE"
    And the HTTP mock "customer-unavailable" should have these completed attempts
      | attempt | status | service min | service max | gap min | gap max |
      | 1       | 503    |             |             |         |         |
      | 2       | 503    |             |             |         |         |
    And every request to HTTP mock "customer-unavailable" should have header "X-Correlation-ID" equal to "${traceId}"
    And every request to HTTP mock "customer-unavailable" should omit header "Authorization"
    And every request to HTTP mock "customer-unavailable" should match "requests/customer-lookup.yaml"
    And the HTTP provider "bank" should have received no requests
    And the HTTP mock "authorize-payment" should not have been called

  @repeated
  Scenario: Repeating the same failed payment starts a new pair of lookups
    Given I start observing HTTP provider "customer"
    And I start observing HTTP provider "bank"
    And the HTTP mock "four-failures" is enabled with definition
      """yaml
      provider: customer
      request: {method: GET, path: "/customers/${customerId}"}
      responses: [{status: 503}, {status: 503}, {status: 503}, {status: 503}]
      """
    And I generate a UUID as "key"
    And I generate a UUID as "traceId"
    And I set the HTTP request headers
      | name             | value      |
      | X-Correlation-ID | ${traceId} |
      | Idempotency-Key  | ${key}     |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 503
    And the HTTP response field "$.code" should equal "CUSTOMER_UNAVAILABLE"
    And the HTTP mock "four-failures" call count should equal 2
    And every request to HTTP mock "four-failures" should match "requests/customer-lookup.yaml"
    And the HTTP provider "customer" should have served only HTTP mock "four-failures"
    And the HTTP provider "bank" should have received no requests
    Given I generate a UUID as "traceId"
    And I set the HTTP request headers
      | name             | value      |
      | X-Correlation-ID | ${traceId} |
      | Idempotency-Key  | ${key}     |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 503
    And the HTTP response field "$.code" should equal "CUSTOMER_UNAVAILABLE"
    And the HTTP mock "four-failures" should have these completed attempts
      | attempt | status | service min | service max | gap min | gap max |
      | 1       | 503    |             |             |         |         |
      | 2       | 503    |             |             |         |         |
      | 3       | 503    |             |             |         |         |
      | 4       | 503    |             |             |         |         |
    And the HTTP mock "four-failures" attempt 3 request should match "requests/customer-lookup.yaml"
    And the HTTP mock "four-failures" attempt 4 request should match "requests/customer-lookup.yaml"
    And the HTTP provider "customer" should have served only HTTP mock "four-failures"
    And the HTTP provider "bank" should have received no requests
