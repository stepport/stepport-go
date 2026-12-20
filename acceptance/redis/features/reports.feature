@needs-redis
Feature: Cache a completed report of the payments live at submission

  Background:
    Given I generate a UUID as "customerId"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/payment-created.json"
    And I save the HTTP response field "$.id" as "firstPayment"
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/payment-created.json"
    And I save the HTTP response field "$.id" as "secondPayment"

  @P78
  Scenario: Cache the two submitted payments under the original report ID
    When I send an HTTP request to "POST /reports"
    Then the HTTP response status should be 202
    And the HTTP response field "$.status" should equal "PENDING"
    And I save the HTTP response field "$.id" as "reportId"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response status should be 200
    And the HTTP response body should match "redis/report.json"
    And the Redis record "reportResult" for "reportId" should be present
    And the Redis record "reportResult" for "reportId" should match "redis/report.json"
    And the HTTP mock "get-customer" should have been called 2 times
    And the HTTP mock "authorize-payment" should have been called 2 times

  @P79
  Scenario: Release a held report after a third payment without changing the snapshot
    Given I name the next HTTP request "submission"
    When I send an HTTP request to "POST /reports?mode=hold"
    Then the HTTP response status should be 202
    And the HTTP response field "$.status" should equal "PENDING"
    And I save the HTTP response field "$.id" as "reportId"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    When I send an HTTP request to "GET /reports/${reportId}"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${reportId}"
    And the HTTP response field "$.status" should equal "PENDING"
    And the Redis record "reportResult" for "reportId" should be absent
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/payment-created.json"
    And I save the HTTP response field "$.id" as "thirdPayment"
    And the Redis record "reportResult" for "reportId" should be absent
    When I send an HTTP request to "PUT /reports/${reportId}"
    Then the HTTP response status should be 204
    When I select the HTTP response for "submission"
    And I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response status should be 200
    And the HTTP response body should match "redis/report.json"
    And the Redis record "reportResult" for "reportId" should match "redis/report.json"
    And the HTTP mock "get-customer" should have been called 3 times
    And the HTTP mock "authorize-payment" should have been called 3 times

  @P80
  Scenario: Leave no cached result for a failed report
    When I send an HTTP request to "POST /reports?mode=fail"
    Then the HTTP response status should be 202
    And the HTTP response field "$.status" should equal "PENDING"
    And I save the HTTP response field "$.id" as "reportId"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "FAILED" within "3s"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${reportId}"
    And the HTTP response field "$.status" should equal "FAILED"
    And the Redis record "reportResult" for "reportId" should be absent
    And the HTTP mock "get-customer" should have been called 2 times
    And the HTTP mock "authorize-payment" should have been called 2 times

  @P81
  Scenario: Repeated status reads keep the cached report and its original expiry
    When I send an HTTP request to "POST /reports"
    Then the HTTP response status should be 202
    And the HTTP response field "$.status" should equal "PENDING"
    And I save the HTTP response field "$.id" as "reportId"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response status should be 200
    And the HTTP response body should match "redis/report.json"
    And the Redis record "reportResult" for "reportId" should match "redis/report.json"
    When I send an HTTP request to "GET /reports/${reportId}"
    Then the HTTP response status should be 200
    And the HTTP response body should match "redis/report.json"
    And the Redis record "reportResult" for "reportId" should match "redis/report.json"
    When I send an HTTP request to "GET /reports/${reportId}"
    Then the HTTP response status should be 200
    And the HTTP response body should match "redis/report.json"
    And the Redis record "reportResult" for "reportId" should match "redis/report.json"
    And the HTTP mock "get-customer" should have been called 2 times
    And the HTTP mock "authorize-payment" should have been called 2 times

  @P84
  Scenario: Wait for the submitted count and retrieve the report using the verified cache ID
    Given I name the next HTTP request "submission"
    When I send an HTTP request to "POST /reports?mode=hold"
    Then the HTTP response status should be 202
    And the HTTP response field "$.status" should equal "PENDING"
    And I save the HTTP response field "$.id" as "reportId"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    And the Redis record "reportResult" for "reportId" should be absent within "3s"
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/payment-created.json"
    And I save the HTTP response field "$.id" as "thirdPayment"
    And the Redis record "reportResult" for "reportId" should be absent
    When I send an HTTP request to "PUT /reports/${reportId}"
    Then the HTTP response status should be 204
    And the Redis record "reportResult" for "reportId" should match "redis/report.json" within "3s"
    And I save the Redis record "reportResult" for "reportId" field "$.id" as "cachedReportId"
    And the HTTP response status should be 204
    When I select the HTTP response for "submission"
    And I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response body should match "redis/report.json"
    When I send an HTTP request to "GET /reports/${cachedReportId}"
    Then the HTTP response status should be 200
    And the HTTP response body should match "redis/report.json"
    And the Redis record "reportResult" for "reportId" should be present within "3s"
    And the HTTP mock "get-customer" should have been called 3 times
    And the HTTP mock "authorize-payment" should have been called 3 times
