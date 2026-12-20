@needs-reports
Feature: Observe a single asynchronous report without resubmitting it

  @P71
  Scenario: Follow the status Location and keep the original submission
    Given I start observing HTTP provider "bank"
    And I name the next HTTP request "submission"
    When I send an HTTP request to "POST /reports"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "reportId"
    And I save the HTTP response header "Location" as "statusURL"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response status for "submission" should be 202
    And the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${reportId}"
    And the HTTP response field "$.status" should equal "COMPLETED"
    When I select the HTTP response for "submission"
    Then the HTTP response status should be 202
    And the HTTP response field "$.status" should equal "PENDING"
    And the HTTP response header "Location" should equal "${statusURL}"
    And the HTTP provider "bank" should have received no requests

  @P72
  Scenario: Stop when the asynchronous report enters its failed state
    When I send an HTTP request to "POST /reports?mode=fail"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "reportId"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "FAILED" within "3s"
    Then the HTTP response field "$.status" should equal "FAILED"
    And the HTTP response field "$.id" should equal "${reportId}"

  @P73
  Scenario: Release a held report explicitly and poll the original Location
    Given I name the next HTTP request "held"
    When I send an HTTP request to "POST /reports?mode=hold"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "reportId"
    When I send an HTTP request to "GET /reports/${reportId}"
    Then the HTTP response field "$.status" should equal "PENDING"
    When I send an HTTP request to "PUT /reports/${reportId}"
    Then the HTTP response status should be 204
    When I select the HTTP response for "held"
    And I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response field "$.status" should equal "COMPLETED"
    And the HTTP response field "$.id" should equal "${reportId}"
