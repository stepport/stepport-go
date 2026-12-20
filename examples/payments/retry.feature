Feature: Recover from a failed customer lookup

  Scenario: Authorize once after the second lookup succeeds
    Given I generate a UUID as "customerId"
    And the HTTP mock "customer-recovers" is enabled
    And the HTTP mock "authorize-payment" is enabled
    And I generate a UUID as "traceId"
    And I set the HTTP request headers
      | name             | value      |
      | X-Correlation-ID | ${traceId} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    And the HTTP mock "customer-recovers" should have been called 2 times
    And every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"
    And the HTTP mock "customer-recovers" attempt 1 should have recorded status 503
    And the HTTP mock "customer-recovers" attempt 2 should have recorded status 200
    And the HTTP mock "authorize-payment" should have been called once
