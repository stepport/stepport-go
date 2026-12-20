Feature: Compare assertions on the same buffered response

  @payment
  Scenario: Keep the full payment contract alongside selected properties
    Given I generate a UUID as "customerId"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response header "Content-Type" should equal "application/json"
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    And the HTTP response body should be at most 256 bytes
    And the HTTP response time for "completion" should be at most "5s"
    And the selected response should satisfy
      | property            | comparison | expected         |
      | status              | exactly    | 201              |
      | header Content-Type | exactly    | application/json |
      | field $.status      | exactly    | "AUTHORIZED"     |
      | bytes               | at most    | 256              |
      | completion          | at most    | 5s               |
    And the HTTP response body should match "responses/payment-created.json"
    And the HTTP mock "authorize-payment" should have been called once

  @receipt
  Scenario Outline: Reuse the receipt contract for <profile>
    When I send an HTTP request to "GET /test/receipt/<profile>"
    Then the HTTP response status should be 200
    And the HTTP response header "Content-Type" should equal "text/plain; charset=utf-8"
    And the HTTP response body should be 4 bytes
    And the HTTP response time for "completion" should be at most "2s"
    And the selected response should satisfy
      | property            | comparison | expected                  |
      | status              | exactly    | 200                       |
      | header Content-Type | exactly    | text/plain; charset=utf-8 |
      | bytes               | exactly    | 4                         |
      | completion          | at most    | 2s                        |
    And the selected response should satisfy "receipt.json"

    Examples:
      | profile  |
      | fixed    |
      | streamed |

  @receipt
  Scenario: A single check on an empty receipt
    When I send an HTTP request to "GET /test/receipt/empty"
    Then the HTTP response body should be empty
    And the selected response should satisfy
      | property | comparison | expected |
      | bytes    | exactly    | 0        |
