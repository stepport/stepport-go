Feature: Service health

  Scenario: The service is up
    When I send an HTTP request to "health"
    Then the HTTP response status should be 200
    And the HTTP response body should match "health.json"
