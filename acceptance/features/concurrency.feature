@needs-concurrency
Feature: Resolve overlapping writes on one isolated payment service

  Background:
    Given I generate a UUID as "customerId"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled

  @P74
  Scenario: Reuse one authorisation across two concurrent creates
    Given I generate a UUID as "key"
    When I send concurrent HTTP requests
      """yaml
      - name: first
        target: create-payment
        file: requests/payment.json
        headers: {Idempotency-Key: "${key}"}
        timeout: 4s
      - name: second
        target: create-payment
        file: requests/payment.json
        headers: {Idempotency-Key: "${key}"}
        timeout: 4s
      """
    Then the concurrent HTTP responses should have statuses "201,201"
    And the HTTP response status for "first" should be 201
    And the HTTP response status should be 201
    When I select the HTTP response for "first"
    And I save the HTTP response field "$.id" as "paymentId"
    Then the HTTP response field "$.status" should equal "AUTHORIZED"
    When I select the HTTP response for "second"
    Then the HTTP response field "$.id" should equal "${paymentId}"
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once

  @P75
  Scenario: Keep the winning amount when concurrent inputs share a key
    Given I generate a UUID as "key"
    When I send concurrent HTTP requests
      """yaml
      - name: standard
        target: create-payment
        file: requests/payment.json
        headers: {Idempotency-Key: "${key}", X-Correlation-ID: standard}
      - name: changed
        target: create-payment
        json: {customerId: "${customerId}", amount: 9999, currency: BRL}
        headers: {Idempotency-Key: "${key}", X-Correlation-ID: changed}
      """
    Then the concurrent HTTP responses should have statuses "201,409"
    When I select the concurrent HTTP response with status 409
    Then the HTTP response field "$.code" should equal "IDEMPOTENCY_CONFLICT"
    When I select the concurrent HTTP response with status 201
    And I save the HTTP response field "$.id" as "paymentId"
    And I save the HTTP response field "$.amount" as "capturedAmount"
    And I send an HTTP request to "get-payment"
    Then the HTTP response field "$.amount" should equal "${capturedAmount}"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once

  @P76
  Scenario: Refund a payment exactly once under contention
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"
    When I send concurrent HTTP requests
      """yaml
      - {name: left, target: refund-payment}
      - {name: right, target: refund-payment}
      """
    Then the concurrent HTTP responses should have statuses "200,409"
    When I select the concurrent HTTP response with status 200
    Then the HTTP response field "$.status" should equal "REFUNDED"
    When I select the concurrent HTTP response with status 409
    Then the HTTP response field "$.code" should equal "ALREADY_REFUNDED"
    When I send an HTTP request to "get-payment"
    Then the HTTP response field "$.status" should equal "REFUNDED"
    And the HTTP mock "authorize-payment" should have been called once

  @P77
  Scenario: Keep exactly one of two changes made with the same payment validator
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"
    When I send an HTTP request to "get-payment"
    And I save the HTTP response header "ETag" as "validator"
    When I send concurrent HTTP requests
      """yaml
      - name: north
        target: update-payment
        headers: {If-Match: "${validator}"}
        json: {description: North}
      - name: south
        target: update-payment
        headers: {If-Match: "${validator}"}
        json: {description: South}
      """
    Then the concurrent HTTP responses should have statuses "200,412"
    When I select the concurrent HTTP response with status 412
    Then the HTTP response field "$.code" should equal "PRECONDITION_FAILED"
    When I select the concurrent HTTP response with status 200
    And I save the HTTP response field "$.description" as "winningDescription"
    And I send an HTTP request to "get-payment"
    Then the HTTP response field "$.description" should equal "${winningDescription}"
    And the HTTP mock "get-customer" should have been called once
    And the HTTP mock "authorize-payment" should have been called once
