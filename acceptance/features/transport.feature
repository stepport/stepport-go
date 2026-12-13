@needs-transport
Feature: Inspect HTTP behavior independently of payment state

  @P21
  Scenario: Round trip a locale cookie
    Given I set the HTTP request cookies
      | name   | value |
      | locale | pt-BR |
    When I send an HTTP request to "echo-cookie"
    Then the HTTP response status should be 200
    And the HTTP response cookie "locale" should equal "pt-BR"

  @P22
  Scenario: Inspect the redirect before following it
    When I send an HTTP request to "inspect-redirect"
    Then the HTTP response status should be 302
    And the HTTP response header "Location" should equal "/health"

  @P23
  Scenario: Follow the redirect to the health endpoint
    When I send an HTTP request to "follow-redirect"
    Then the HTTP response status should be 200
    And the HTTP response field "$.status" should equal "UP"

  @P24
  Scenario: Preserve XML text when echoing a receipt
    When I send an HTTP request to "echo-xml" with body
      """xml
      <receipt><reference>A &amp; B</reference></receipt>
      """
    Then the HTTP response status should be 200
    And the HTTP response body should match "responses/receipt.xml"
