@needs-resilience
Feature: Handle dependency failures without repeating a charge

  Background:
    Given I generate a UUID as "customerId"

  @P10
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
    And the HTTP mock "customer-recovers" should have been called 2 times
    And every request to HTTP mock "customer-recovers" should have header "X-Correlation-ID" equal to "${traceId}"
    And every request to HTTP mock "customer-recovers" should omit header "Authorization"
    And every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"
    And the HTTP mock "customer-recovers" attempt 1 should have recorded status 503
    And the HTTP mock "customer-recovers" attempt 1 service time should be at least "50ms"
    And the HTTP mock "customer-recovers" attempt 1 service time should be at most "2s"
    And the HTTP mock "customer-recovers" attempt 2 should start at least "50ms" after the previous attempt started
    And the HTTP mock "customer-recovers" attempt 2 should start at most "2s" after the previous attempt started
    And the HTTP mock "customer-recovers" attempt 2 request should match "requests/customer-lookup.yaml"
    And the HTTP mock "customer-recovers" attempt 2 should have recorded status 200
    And the HTTP mock "customer-recovers" attempt 2 should have recorded header "Content-Type" equal to "application/json"
    And the HTTP mock "customer-recovers" attempt 2 recorded body should match "responses/customer.json"
    And the HTTP mock "authorize-payment" should have been called once

  @P11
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
    And the HTTP mock "customer-unavailable" should have been called 2 times
    And every request to HTTP mock "customer-unavailable" should have header "X-Correlation-ID" equal to "${traceId}"
    And every request to HTTP mock "customer-unavailable" should omit header "Authorization"
    And every request to HTTP mock "customer-unavailable" should match "requests/customer-lookup.yaml"
    And the HTTP mock "customer-unavailable" attempt 1 should have recorded status 503
    And the HTTP mock "customer-unavailable" attempt 2 should have recorded status 503
    And the HTTP provider "bank" should have received no requests
    And the HTTP mock "authorize-payment" should not have been called

  @P12
  Scenario: Report a bank timeout with a single authorization attempt
    Given the HTTP mock "get-customer" is enabled
    And the HTTP mock "slow-bank" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 504
    And the HTTP response field "$.code" should equal "BANK_TIMEOUT"
    And the HTTP response time should be within "1500ms"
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

  @P32
  Scenario: Recognize a bank connection closed without an HTTP response
    Given the HTTP mock "get-customer" is enabled
    And the HTTP mock "broken-bank" is enabled with response
      """yaml
      fault: emptyResponse
      """
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 502
    And the HTTP response field "$.code" should equal "INVALID_BANK_RESPONSE"
    And the HTTP mock "broken-bank" should have been called once
    And the HTTP mock "broken-bank" attempt 1 should have recorded fault "emptyResponse"

  @P37
  Scenario: Reuse the same key after customer lookup fails before bank contact
    Given the HTTP mock "customer-reopens" is enabled
    And the HTTP mock "authorize-payment" is enabled
    And I generate a UUID as "key"
    And I generate a UUID as "traceId"
    And I set the HTTP request headers
      | name             | value      |
      | Idempotency-Key  | ${key}     |
      | X-Correlation-ID | ${traceId} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 503
    And the HTTP response field "$.code" should equal "CUSTOMER_UNAVAILABLE"
    And the HTTP mock "customer-reopens" should have been called 2 times
    And the HTTP mock "authorize-payment" should not have been called
    And I set the HTTP request headers
      | name             | value      |
      | Idempotency-Key  | ${key}     |
      | X-Correlation-ID | ${traceId} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    And the HTTP mock "customer-reopens" should have been called 3 times
    And the HTTP mock "customer-reopens" attempt 1 should have recorded status 503
    And the HTTP mock "customer-reopens" attempt 2 should have recorded status 503
    And the HTTP mock "customer-reopens" attempt 3 should have recorded status 200
    And the HTTP mock "authorize-payment" should have been called once

  @P38
  Scenario: Preserve a declined decision after a rejected refund
    Given the HTTP mock "get-customer" is enabled
    And the HTTP mock "decline-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "DECLINED"
    And I save the HTTP response field "$.id" as "paymentId"
    When I send an HTTP request to "refund-payment"
    Then the HTTP response status should be 409
    And the HTTP response field "$.code" should equal "NOT_AUTHORIZED"
    When I send an HTTP request to "get-payment"
    Then the HTTP response status should be 200
    And the HTTP response field "$.status" should equal "DECLINED"
    And the HTTP mock "decline-payment" should have been called once

  @P40
  Scenario: Do not retry a bank authorization after a connection reset
    Given the HTTP mock "get-customer" is enabled
    And the HTTP mock "broken-bank" is enabled with response
      """yaml
      fault: connectionReset
      """
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 502
    And the HTTP response field "$.code" should equal "INVALID_BANK_RESPONSE"
    And the HTTP mock "broken-bank" should have been called once
    And the HTTP mock "broken-bank" attempt 1 should have recorded fault "connectionReset"

  @P41
  Scenario: Do not resubmit a bank authorization on throttling
    Given the HTTP mock "get-customer" is enabled
    And the HTTP mock "broken-bank" is enabled with response
      """yaml
      status: 429
      headers: {Retry-After: "1"}
      """
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 502
    And the HTTP response field "$.code" should equal "INVALID_BANK_RESPONSE"
    And the HTTP mock "broken-bank" should have been called once
    And the HTTP mock "broken-bank" attempt 1 should have recorded status 429
    And the HTTP mock "broken-bank" attempt 1 should have recorded header "Retry-After" equal to "1"
