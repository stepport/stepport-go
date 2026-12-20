Feature: Upload a receipt and inspect the wire format independently

  @P60 @needs-authorization
  Scenario: Upload repeated notes, binary and empty files and retain the original payment
    Given I generate a UUID as "customerId"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"
    When I name the next HTTP request "upload"
    And I send a multipart form to "POST /payments/${paymentId}/attachments"
      | name | type                     | value | file               |
      | note | text/plain               | first |                    |
      | note | text/plain               | café  |                    |
      | file | application/octet-stream |       | uploads/sample.bin |
      | file | application/octet-stream |       | uploads/empty.bin  |
    Then the HTTP response status should be 200
    And the HTTP response body should match "responses/attachments.json"
    When I send a multipart form to "POST /payments/${paymentId}/attachments"
      | name | type       | value | file |
      | note | text/plain | first |      |
    Then the HTTP response status should be 400
    And the HTTP response field "$.code" should equal "INVALID_REQUEST"
    And I select the HTTP response for "upload"
    And the HTTP response body should match "responses/attachments.json"
    And the HTTP mock "authorize-payment" should have been called once

  @P61 @needs-mocks
  Scenario: Inspect the actual binary parts at a direct bank mock
    Given I generate a UUID as "customerId"
    And the HTTP mock "attachments" is enabled with definition
      """yaml
      provider: bank
      request: {method: POST, path: "/attachments/${customerId}"}
      response: {status: 204}
      """
    When I send a multipart form to "POST ${env.BANK_URL}/attachments/${customerId}"
      | name | type                     | value | file               |
      | note | text/plain               | first |                    |
      | note | text/plain               | café  |                    |
      | file | application/octet-stream |       | uploads/sample.bin |
      | file | application/octet-stream |       | uploads/empty.bin  |
    Then the HTTP response status should be 204
    And the HTTP mock "attachments" should have been called once
    And the HTTP mock "attachments" attempt 1 multipart parts should match "requests/parts.json"
    And every request to HTTP mock "attachments" should omit header "Authorization"

  @P62 @needs-mocks
  Scenario: Preserve repeated form values and escape reserved characters
    Given I generate a UUID as "customerId"
    And the HTTP mock "form" is enabled with definition
      """yaml
      provider: bank
      request: {method: POST, path: "/form/${customerId}"}
      response: {status: 204}
      """
    When I send a URL-encoded form to "POST ${env.BANK_URL}/form/${customerId}"
      | name | value        |
      | tag  | café + 10%   |
      | tag  | a&b=c        |
    Then the HTTP response status should be 204
    And the HTTP mock "form" should have been called once
    And the HTTP mock "form" request header "Content-Type" should equal "application/x-www-form-urlencoded"
    And the HTTP mock "form" request should match "requests/form.yaml"
