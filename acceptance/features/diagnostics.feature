@needs-diagnostics @expected-failure
Feature: Diagnose a failing test without disclosing credentials

  @P25
  Scenario: Identify a missing request fixture before sending anything
    When I send an HTTP request to "create-payment" using "requests/absent.json"

  @P26
  Scenario: Locate a mismatched amount in the payment response
    Given I generate a UUID as "customerId"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response body should match "responses/wrong-amount.json"

  @P27
  Scenario: Hide an invalid bearer token in a status mismatch
    Given I generate a UUID as "customerId"
    And I set the HTTP request headers
      | name          | value                       |
      | Authorization | Bearer ${env.INVALID_TOKEN} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
