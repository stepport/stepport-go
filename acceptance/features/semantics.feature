@needs-authorization
Feature: Use payment validators and verify the selected representation

  Background:
    Given I generate a UUID as "customerId"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"

  @P63
  Scenario: Revalidate a cached payment and preserve the winning conditional write
    Given I name the next HTTP request "initial"
    When I send an HTTP request to "get-payment"
    Then the HTTP response status should be 200
    And the HTTP response header "ETag" value count should be 1
    And I save the HTTP response header "ETag" as "validator"
    Given I set the HTTP request headers
      | name          | value        |
      | If-None-Match | ${validator} |
    When I send an HTTP request to "get-payment"
    Then the HTTP response status should be 304
    And the HTTP response body should be empty
    And the HTTP response header "ETag" should equal "${validator}"
    And the HTTP response header "Cache-Control" should equal "private, no-cache"
    And the HTTP response header "Vary" value 1 should equal "Accept"
    Given I set the HTTP request headers
      | name     | value        |
      | If-Match | ${validator} |
    When I send an HTTP request to "update-payment" with body
      """json
      {"description":"Order 714"}
      """
    Then the HTTP response status should be 200
    And the HTTP response should match operation "updatePayment" in "contracts/payments.json"
    And the HTTP response header "ETag" should differ from "${validator}"
    And I save the HTTP response header "etag" as "changed"
    Given I select the HTTP response for "initial"
    And I save the HTTP response header "ETag" as "stale"
    And I set the HTTP request headers
      | name     | value    |
      | If-Match | ${stale} |
    When I send an HTTP request to "update-payment" with body
      """json
      {"description":"Lost update"}
      """
    Then the HTTP response status should be 412
    And the HTTP response should match operation "updatePayment" in "contracts/payments.json"
    Given I set the HTTP request headers
      | name          | value    |
      | If-None-Match | ${stale} |
    When I send an HTTP request to "get-payment"
    Then the HTTP response status should be 200
    And the HTTP response header "ETag" should equal "${changed}"
    And the HTTP response field "$.description" should equal "Order 714"
    And the HTTP mock "authorize-payment" should have been called once

  @P64
  Scenario: Reject malformed validators and retain unconditional updates
    Given I set the HTTP request headers
      | name          | value    |
      | If-None-Match | unquoted |
    When I send an HTTP request to "get-payment"
    Then the HTTP response status should be 400
    And the HTTP response field "$.code" should equal "INVALID_REQUEST"
    Given I set the HTTP request headers
      | name     | value    |
      | If-Match | unquoted |
    When I send an HTTP request to "update-payment" with body
      """json
      {"description":"Rejected"}
      """
    Then the HTTP response status should be 400
    And the HTTP response field "$.code" should equal "INVALID_REQUEST"
    When I send an HTTP request to "get-payment"
    Then the HTTP response body should match "responses/payment-created.json"
    When I send an HTTP request to "update-payment" with body
      """json
      {"description":"Order 714"}
      """
    Then the HTTP response status should be 200
    And the HTTP response field "$.description" should equal "Order 714"
    And the HTTP mock "authorize-payment" should have been called once

  @P65
  Scenario: Validate full and summary payments and reject unsupported media
    When I send an HTTP request to "get-payment"
    Then the HTTP response status should be 200
    And the HTTP response should match operation "getPayment" in "contracts/payments.json"
    And the HTTP response header "Content-Type" should equal "application/json"
    And I save the HTTP response header "ETag" as "validator"
    Given I set the HTTP request headers
      | name          | value                                |
      | Accept        | application/vnd.stepport.summary+json |
      | If-None-Match | ${validator}                         |
    When I send an HTTP request to "get-payment"
    Then the HTTP response status should be 200
    And the HTTP response header "Content-Type" should equal "application/vnd.stepport.summary+json"
    And the HTTP response header "ETag" should differ from "${validator}"
    And the HTTP response header "Vary" should equal "Accept"
    And the HTTP response should match operation "getPayment" in "contracts/payments.json"
    And the HTTP response field "$.id" should equal "${paymentId}"
    Given I set the HTTP request headers
      | name   | value     |
      | Accept | image/png |
    When I send an HTTP request to "get-payment"
    Then the HTTP response status should be 406
    And the HTTP response should match operation "getPayment" in "contracts/payments.json"
    When I send an HTTP request to "update-payment" with body
      """text
      unsupported
      """
    Then the HTTP response status should be 415
    And the HTTP response should match operation "updatePayment" in "contracts/payments.json"

  @P66
  Scenario: Read metadata without retrieving a second payment body
    When I send an HTTP request to "get-payment"
    Then I save the HTTP response header "Content-Length" as "length"
    And I save the HTTP response header "ETag" as "validator"
    When I send an HTTP request to "HEAD /payments/${paymentId}"
    Then the HTTP response status should be 200
    And the HTTP response body should be empty
    And the HTTP response header "Content-Length" should equal "${length}"
    And the HTTP response header "ETag" should equal "${validator}"
    And the HTTP response header "Content-Type" should equal "application/json"
    And the HTTP response header "Vary" should equal "Accept"
    When I send an HTTP request to "OPTIONS /payments/${paymentId}"
    Then the HTTP response status should be 204
    And the HTTP response body should be empty
    And the HTTP response header "Allow" should equal "GET, HEAD, PATCH, DELETE, OPTIONS"
    And the HTTP response header "Access-Control-Allow-Origin" value count should be 0
    And the HTTP mock "authorize-payment" should have been called once

  @P67
  Scenario: Authorise only the permitted cross-origin preflight
    Given I remove the HTTP request header "Authorization"
    And I set the HTTP request headers
      | name                           | value                           |
      | Origin                         | https://client.example          |
      | Access-Control-Request-Method  | GET                             |
      | Access-Control-Request-Headers | Authorization, X-Correlation-ID |
    When I send an HTTP request to "OPTIONS /payments/${paymentId}"
    Then the HTTP response status should be 204
    And the HTTP response header "Access-Control-Allow-Origin" should equal "https://client.example"
    And the HTTP response header "Access-Control-Allow-Methods" should equal "GET"
    And the HTTP response header "Access-Control-Allow-Headers" should equal "Authorization, X-Correlation-ID"
    Given I remove the HTTP request header "Authorization"
    And I set the HTTP request headers
      | name                          | value                   |
      | Origin                        | https://unknown.example |
      | Access-Control-Request-Method | GET                     |
    When I send an HTTP request to "OPTIONS /payments/${paymentId}"
    Then the HTTP response status should be 403
    And the HTTP response field "$.code" should equal "CORS_FORBIDDEN"
    And the HTTP response header "Access-Control-Allow-Origin" value count should be 0
    When I send an HTTP request to "get-payment"
    Then the HTTP response status should be 200
    And the HTTP mock "authorize-payment" should have been called once
