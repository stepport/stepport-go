Feature: Remember a customer
  Scenario: Share a generated identifier
    Given I generate a UUID as "customerId"
    Then I have a value named "customerId"
