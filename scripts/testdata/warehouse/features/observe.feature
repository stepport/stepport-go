Feature: Observe a stock update

  Scenario: Verify one arrival before reserving any stock
    Given I generate a UUID as "batch"
    And I start the RabbitMQ observer "stock"
    When I send an HTTP request to "restock"
    Then the HTTP response status should be 201
    And the RabbitMQ observer "stock" should receive an event matching "changed.json" within "2s"
    And the RabbitMQ observer "stock" delivery count over "2s" should equal 1
