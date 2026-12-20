@needs-postgresql
Feature: Observe every creation for one customer

  @P82
  Scenario: Preserve the approved and declined payments through replay and conflict
    Given I generate a UUID as "customerId"
    And I generate a UUID as "keyA"
    And I generate a UUID as "keyB"
    And I generate a UUID as "invalidTrace"
    And I generate a UUID as "firstTrace"
    And I generate a UUID as "secondTrace"
    And I generate a UUID as "replayTrace"
    And I generate a UUID as "conflictTrace"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "decide-payments" is enabled
    And I set the HTTP request headers
      | name             | value           |
      | Idempotency-Key  | ${keyA}         |
      | X-Correlation-ID | ${invalidTrace} |
    When I send an HTTP request to "create-payment" with body
      """json
      {"customerId":"${customerId}","amount":0,"currency":"BRL"}
      """
    Then the HTTP response status should be 400
    And the HTTP response field "$.code" should equal "INVALID_AMOUNT"
    And the HTTP response header "X-Correlation-ID" should equal "${invalidTrace}"
    And the PostgreSQL query "paymentHistory" should return rows using "postgresql/empty.json"
    And the HTTP mock "get-customer" should not have been called
    And the HTTP mock "decide-payments" should not have been called

    Given I set the HTTP request headers
      | name             | value         |
      | Idempotency-Key  | ${keyA}       |
      | X-Correlation-ID | ${firstTrace} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/payment-created.json"
    And I save the HTTP response field "$.id" as "paymentId"
    And the HTTP response header "Location" should equal "/payments/${paymentId}"
    And the HTTP response header "X-Correlation-ID" should equal "${firstTrace}"
    And the PostgreSQL query "paymentHistory" should return rows using "postgresql/first.json"

    Given I set the HTTP request headers
      | name             | value          |
      | Idempotency-Key  | ${keyB}        |
      | X-Correlation-ID | ${secondTrace} |
    When I send an HTTP request to "create-payment" with body
      """json
      {"customerId":"${customerId}","amount":9999,"currency":"BRL"}
      """
    Then the HTTP response status should be 201
    And the HTTP response body should match "postgresql/declined.json"
    And I save the HTTP response field "$.id" as "declinedId"
    And the HTTP response header "Location" should equal "/payments/${declinedId}"
    And the HTTP response header "X-Correlation-ID" should equal "${secondTrace}"
    And the PostgreSQL query "paymentHistory" should return rows using "postgresql/history.json"

    Given I set the HTTP request headers
      | name             | value          |
      | Idempotency-Key  | ${keyA}        |
      | X-Correlation-ID | ${replayTrace} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/payment-created.json"
    And the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response header "Location" should equal "/payments/${paymentId}"
    And the HTTP response header "X-Correlation-ID" should equal "${replayTrace}"
    And the PostgreSQL query "paymentHistory" should return rows using "postgresql/unordered.json"

    Given I set the HTTP request headers
      | name             | value            |
      | Idempotency-Key  | ${keyA}          |
      | X-Correlation-ID | ${conflictTrace} |
    When I send an HTTP request to "create-payment" with body
      """json
      {"customerId":"${customerId}","amount":9999,"currency":"BRL"}
      """
    Then the HTTP response status should be 409
    And the HTTP response field "$.code" should equal "IDEMPOTENCY_CONFLICT"
    And the HTTP response header "X-Correlation-ID" should equal "${conflictTrace}"
    And the PostgreSQL query "paymentHistory" should return rows using "postgresql/history.json"
    And the HTTP mock "get-customer" should have been called 2 times
    And the HTTP mock "decide-payments" should have been called 2 times

  @P83
  Scenario: Compare a typed projection with repeated rows and distinct nulls
    Given I generate a UUID as "customerId"
    Then the PostgreSQL query "paymentDetails" should return rows using "postgresql/details.json"
