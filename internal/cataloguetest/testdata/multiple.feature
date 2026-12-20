@needs-sample
Feature: Offline catalogue checks

  @P90
  Scenario: Use all three forms
    Given sample 1
    When sample rows
      | name   | value |
      | amount | 1250  |
    Then sample body
      """json
      {"amount":1250}
      """
