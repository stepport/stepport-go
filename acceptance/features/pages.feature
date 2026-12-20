@needs-lifecycle
Feature: Traverse a complete filtered payment list

  Background:
    Given I generate a UUID as "customerId"

  @P68
  Scenario: Finish an empty payment page without a second request
    Given I set the HTTP request query parameters
      | name       | value         |
      | customerId | ${customerId} |
      | limit      | 2             |
    Then I check HTTP pages from "list-payments" against "pages/empty.json" within "3s"

  @P69
  Scenario: Find a single previously submitted payment on the only page
    Given the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    And I name the next HTTP request "creation"
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"
    Given I set the HTTP request query parameters
      | name       | value         |
      | customerId | ${customerId} |
      | limit      | 1             |
    Then I check HTTP pages from "list-payments" against "pages/single.json" within "3s"
    And the HTTP response status for "creation" should be 201
    And the HTTP response status should be 201
    And the HTTP mock "authorize-payment" call count should equal 1

  @P70
  Scenario: Keep both decision filters and the customer across a page boundary
    Given the HTTP mock "get-customer" is enabled
    And the HTTP mock "decisions" is enabled with definition
      """yaml
      provider: bank
      request: {method: POST, path: /authorizations}
      responses:
        - {status: 200, json: {decision: AUTHORIZED}}
        - {status: 200, json: {decision: DECLINED}}
        - {status: 200, json: {decision: AUTHORIZED}}
      """
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response field "$.status" should equal "DECLINED"
    And I save the HTTP response field "$.id" as "second"
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "third"
    Given I set the HTTP request query parameters
      | name       | value         |
      | customerId | ${customerId} |
      | status     | DECLINED      |
      | status     | AUTHORIZED    |
      | limit      | 2             |
    Then I check HTTP pages from "list-payments" against "pages/multiple.json" within "3s"
    And the HTTP mock "get-customer" should have been called 3 times
    And the HTTP mock "decisions" should have been called 3 times
