Feature: Inspect completed calls to the active payment mocks

  Scenario: P10 original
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

  Scenario: P10 pilot
    And the HTTP mock "customer-recovers" should have been called 2 times
    And every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"
    And the HTTP mock "customer-recovers" attempt 1 should have recorded status 503
    And the HTTP mock "customer-recovers" attempt 1 service time should be at least "50ms"
    And the HTTP mock "customer-recovers" attempt 1 service time should be at most "2s"
    And the HTTP mock "customer-recovers" attempt 2 should start at least "50ms" after the previous attempt started
    And the HTTP mock "customer-recovers" attempt 2 should start at most "2s" after the previous attempt started
    And the HTTP mock "customer-recovers" attempt 2 should have recorded status 200

  Scenario: P29 original
    And I save header "X-Channel" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "capturedChannel"
    And I save field "$.amount" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selectedAmount"

  Scenario: P29 pilot
    And I save values from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selection"
      | source | selector  | key     |
      | header | X-Channel | channel |
      | field  | $.amount  | amount  |
