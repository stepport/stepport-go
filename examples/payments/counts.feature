Feature: Count customer lookups with a single numeric expectation

  Scenario Outline: Lookups for a payment of <amount> using <lookup>
    Given I generate a UUID as "customerId"
    And the HTTP mock "<lookup>" is enabled
    And the HTTP mock "authorize-payment" is enabled
    When I send an HTTP request to "create-payment" with body
      """json
      {"customerId":"${customerId}","amount":<amount>,"currency":"BRL"}
      """
    Then the HTTP response status should be <status>
    And the HTTP mock "<lookup>" call count should equal <calls>

    Examples:
      | lookup            | amount | status | calls |
      | get-customer      | 0      | 400    | 0     |
      | get-customer      | 1250   | 201    | 1     |
      | customer-recovers | 1250   | 201    | 2     |
