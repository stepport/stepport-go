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

  @P28
  Scenario: Inspect a named response after a later request
    Given I name the next HTTP request "health"
    When I send an HTTP request to "GET /health"
    And I send an HTTP request to "inspect-redirect"
    Then the HTTP response status should be 302
    When I select the HTTP response for "health"
    Then the HTTP response status should be 200
    And the HTTP response time should be within "5s"
    And the HTTP response field "$.status" should equal "UP"

  @P33
  Scenario: Count empty and multibyte receipt bodies after another request
    Given I name the next HTTP request "accented"
    When I send an HTTP request to "GET /test/receipt/utf8"
    Then the HTTP response status should be 200
    When I send an HTTP request to "GET /test/receipt/empty"
    Then the HTTP response status should be 200
    And the HTTP response body should be 0 bytes
    When I send an HTTP request to "GET /test/receipt/fixed"
    Then the HTTP response status should be 200
    And the HTTP response header "Content-Length" should equal "4"
    And the HTTP response body should be at least 4 bytes
    And the HTTP response body should be at most 4 bytes
    When I select the HTTP response for "accented"
    Then the HTTP response body should be 5 bytes

  @P34
  Scenario: Distinguish waiting for receipt headers from waiting for the body
    Given I name the next HTTP request "late-body"
    When I send an HTTP request to "GET /test/receipt/slow-body"
    Then the HTTP response status should be 200
    And the HTTP response body should be 4 bytes
    When I send an HTTP request to "GET /test/receipt/slow-headers"
    Then the HTTP response status should be 200
    And the HTTP response body should be 4 bytes
    And the HTTP response time for "first response byte" should be at least "300ms"
    And the HTTP response time for "headers" should be at least "300ms"
    And the HTTP response time for "body read" should be at most "250ms"
    When I select the HTTP response for "late-body"
    Then the HTTP response time for "headers" should be at most "250ms"
    And the HTTP response time for "first body byte" should be at least "300ms"
    And the HTTP response time for "body read" should be at least "300ms"

  @P35
  Scenario: Read a receipt delivered in two parts without a declared length
    When I send an HTTP request to "GET /test/receipt/streamed"
    Then the HTTP response status should be 200
    And the HTTP response body should be 4 bytes
    And the HTTP response time for "first body byte" should be at most "250ms"
    And the HTTP response time for "completion" should be at least "300ms"
    And the HTTP response time for "completion" should be at most "2s"
