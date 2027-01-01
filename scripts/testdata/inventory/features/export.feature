Feature: Inventory export

  Scenario: Look up the batch from a verified stock snapshot
    When I send an HTTP request to "export"
    Then the HTTP response status should be 202
    And the S3 object "stock" should match "stock.json" within "3s"
    And I save the S3 object "stock" field "$.metadata.batch" as "batchId"
    When I send an HTTP request to "batch"
    Then the HTTP response status should be 200
    And the HTTP response body should match "batch.json"
