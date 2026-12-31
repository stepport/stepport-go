@needs-s3
Feature: Observe report publication at the exact key for the submitted job

  @P99
  Scenario: A completed report of an empty payment collection is present
    Given I name the next HTTP request "submission"
    When I send an HTTP request to "POST /reports"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "reportId"
    And I save the HTTP response header "Location" as "statusURL"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    And the HTTP response body should match "pending.json"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response status for "submission" should be 202
    And the HTTP response status should be 200
    And the HTTP response body should match "completed.json"
    And the S3 object "report" should be present

  @P100
  Scenario: A held report is absent at the check before release
    Given I name the next HTTP request "submission"
    When I send an HTTP request to "POST /reports?mode=hold"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "reportId"
    And I save the HTTP response header "Location" as "statusURL"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    And the HTTP response body should match "pending.json"
    When I send an HTTP request to "GET /reports/${reportId}"
    Then the HTTP response status should be 200
    And the HTTP response body should match "pending.json"
    And the S3 object "report" should be absent
    When I send an HTTP request to "PUT /reports/${reportId}"
    Then the HTTP response status should be 204
    When I select the HTTP response for "submission"
    And I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response status for "submission" should be 202
    And the HTTP response status should be 200
    And the HTTP response body should match "completed.json"
    And the S3 object "report" should match "report.json"

  @P101
  Scenario: A report that explicitly fails before publication is absent at the check
    Given I name the next HTTP request "submission"
    When I send an HTTP request to "POST /reports?mode=fail"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "reportId"
    And I save the HTTP response header "Location" as "statusURL"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    And the HTTP response body should match "pending.json"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "FAILED" within "3s"
    Then the HTTP response status for "submission" should be 202
    And the HTTP response status should be 200
    And the HTTP response body should match "failed.json"
    And the S3 object "report" should be absent

  @P102
  Scenario: A report includes both the authorized and the declined payment
    When I send an HTTP request to "POST /payments" using "authorize.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    When I send an HTTP request to "POST /payments" using "decline.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "DECLINED"
    When I name the next HTTP request "submission"
    And I send an HTTP request to "POST /reports"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "reportId"
    And I save the HTTP response header "Location" as "statusURL"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    And the HTTP response body should match "pending.json"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response status for "submission" should be 202
    And the HTTP response status should be 200
    And the HTTP response body should match "two-payments.json"
    And the S3 object "report" should match "populated.json"

  @P103
  Scenario: Wait for the empty report at its exact key before polling HTTP
    Given I name the next HTTP request "submission"
    When I send an HTTP request to "POST /reports"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "reportId"
    And I save the HTTP response header "Location" as "statusURL"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    And the HTTP response body should match "pending.json"
    And the S3 object "report" should match "report.json" within "3s"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response status for "submission" should be 202
    And the HTTP response status should be 200
    And the HTTP response body should match "completed.json"

  @P104
  Scenario: Use the verified report ID for a subsequent status request
    Given I name the next HTTP request "submission"
    When I send an HTTP request to "POST /reports"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "reportId"
    And I save the HTTP response header "Location" as "statusURL"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    And the HTTP response body should match "pending.json"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response status for "submission" should be 202
    And the HTTP response status should be 200
    And the HTTP response body should match "completed.json"
    And the S3 object "report" should match "report.json"
    And I save the S3 object "report" field "$.body.id" as "objectReportId"
    And I save the S3 object "report" field "$.metadata['report-id']" as "metadataReportId"
    When I send an HTTP request to "GET /reports/${objectReportId}"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${reportId}"
    And the HTTP response field "$.id" should equal "${metadataReportId}"
    And the HTTP response body should match "completed.json"

  @P105
  Scenario: A held report keeps its two submitted payments while another hold expires
    When I send an HTTP request to "POST /payments" using "authorize.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    When I send an HTTP request to "POST /payments" using "decline.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "DECLINED"

    When I name the next HTTP request "submission"
    And I send an HTTP request to "POST /reports?mode=hold"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "reportId"
    And I save the HTTP response header "Location" as "statusURL"
    And the HTTP response header "Location" should equal "/reports/${reportId}"
    And the HTTP response body should match "pending.json"
    And the S3 object "report" should be absent
    When I send an HTTP request to "POST /payments" using "third-payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "AUTHORIZED"

    When I name the next HTTP request "expiry"
    And I send an HTTP request to "POST /reports?mode=hold"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "expiryId"
    And I save the HTTP response header "Location" as "expiryURL"
    And the HTTP response header "Location" should differ from "${statusURL}"
    And the HTTP response header "Location" should equal "/reports/${expiryId}"
    And the HTTP response body should match "expiry-pending.json"
    And the S3 object "expiring" should be absent
    When I send an HTTP request to "GET /reports/${reportId}"
    Then the HTTP response status should be 200
    And the HTTP response body should match "pending.json"
    And the S3 object "report" should be absent

    When I send an HTTP request to "PUT /reports/${reportId}"
    Then the HTTP response status should be 204
    And the S3 object "report" should match "populated.json" within "3s"
    And I save the S3 object "report" field "$.body.id" as "objectReportId"
    When I select the HTTP response for "submission"
    Then the HTTP response status should be 202
    And the HTTP response field "$.id" should equal "${objectReportId}"
    And the HTTP response header "Location" should equal "/reports/${objectReportId}"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response status should be 200
    And the HTTP response body should match "two-payments.json"
    When I send an HTTP request to "GET /reports/${objectReportId}"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${reportId}"
    And the HTTP response body should match "two-payments.json"

    When I send an HTTP request to "PUT /reports/${reportId}"
    Then the HTTP response status should be 409
    And the HTTP response field "$.code" should equal "REPORT_NOT_PENDING"
    When I send an HTTP request to "GET /reports/${reportId}"
    Then the HTTP response status should be 200
    And the HTTP response body should match "two-payments.json"
    When I send an HTTP request to "GET /reports/${expiryId}"
    Then the HTTP response status should be 200
    And the HTTP response body should match "expiry-pending.json"
    And the S3 object "expiring" should be absent

    When I name the next HTTP request "next"
    And I send an HTTP request to "POST /reports"
    Then the HTTP response status should be 202
    And I save the HTTP response field "$.id" as "nextId"
    And I save the HTTP response header "Location" as "nextURL"
    And the HTTP response header "Location" should differ from "${statusURL}"
    And the HTTP response header "Location" should differ from "${expiryURL}"
    And the HTTP response header "Location" should equal "/reports/${nextId}"
    And the HTTP response field "$.status" should equal "PENDING"
    When I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
    Then the HTTP response status should be 200
    And the HTTP response body should match "three-payments.json"
    And the S3 object "next" should match "three.json"

    When I select the HTTP response for "expiry"
    And I poll the HTTP Location until "$.status" changes from "PENDING" to "FAILED" within "8s"
    Then the HTTP response status should be 200
    And the HTTP response body should match "expired.json"
    When I send an HTTP request to "PUT /reports/${expiryId}"
    Then the HTTP response status should be 409
    And the HTTP response field "$.code" should equal "REPORT_NOT_PENDING"
    And the S3 object "expiring" should be absent
