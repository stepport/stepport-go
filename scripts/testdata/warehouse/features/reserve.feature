Feature: Reserve stock

  Scenario: Reserve two units of the item from a verified arrival
    Given I generate a UUID as "batch"
    And I generate a UUID as "commandId"
    And I start the RabbitMQ observer "stock"
    When I send an HTTP request to "restock"
    Then the HTTP response status should be 201
    And the RabbitMQ observer "stock" should receive an event matching "changed.json" within "2s"
    And the RabbitMQ observer "stock" delivery count over "2s" should equal 1
    And I save the RabbitMQ observer "stock" field "$.body.sku" as "item"
    When I send a RabbitMQ command to "reservations" using "reserve.json"
    And I send an HTTP request to "reservation"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${commandId}"
    And the HTTP response body should match "reserved.json"
