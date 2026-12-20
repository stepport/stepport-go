@needs-postgresql
Feature: Use a verified creation in a later HTTP request

  @P85
  Scenario: Retrieve the payment identified by its stored creation
    Given I generate a UUID as "customerId"
    And I generate a UUID as "createTrace"
    And I generate a UUID as "readTrace"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    And I set the HTTP request headers
      | name             | value          |
      | X-Correlation-ID | ${createTrace} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/payment-created.json"
    And I save the HTTP response field "$.id" as "paymentId"
    And the HTTP response header "Location" should equal "/payments/${paymentId}"
    And the HTTP response header "X-Correlation-ID" should equal "${createTrace}"
    And the PostgreSQL query "paymentHistory" should return rows using "postgresql/first.json" within "3s"
    And I save the PostgreSQL result "paymentHistory" field "$[0].id" as "storedPaymentId"

    Given I set the HTTP request headers
      | name             | value        |
      | X-Correlation-ID | ${readTrace} |
    When I send an HTTP request to "get-stored-payment"
    Then the HTTP response status should be 200
    And the HTTP response header "X-Correlation-ID" should equal "${readTrace}"
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response body should match "responses/payment-created.json"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
