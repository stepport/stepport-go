Feature: Observe payments before a streamed response ends

  @P49 @needs-authorization
  Scenario: See a pending payment before authorisation and exactly one terminal event
    Given I generate a UUID as "customerId"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    And I name the next HTTP request "prepared"
    When I send an HTTP request to "POST /test/progress/${customerId}" using "requests/payment.json"
    Then the HTTP response status should be 201
    When I open HTTP stream "progress" to "GET /test/progress/${customerId}"
      | name        | value |
      | format      | sse   |
      | total       | 5s    |
      | first       | 2s    |
      | idle        | 3s    |
      | bytes       | 2048  |
      | recordBytes | 256   |
      | records     | 3     |
    Then HTTP stream "progress" header "Content-Type" should equal "text/event-stream"
    When I read the next SSE event from HTTP stream "progress"
    Then HTTP stream "progress" event type should equal "payment"
    And HTTP stream "progress" event ID should equal "${customerId}-1"
    And HTTP stream "progress" field "$.status" should equal "PENDING"
    And HTTP stream "progress" field "$.label" should equal "café"
    And the HTTP mock "authorize-payment" should not have been called
    When I send an HTTP request to "PUT /test/progress/${customerId}"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"
    And HTTP stream "progress" event ID should equal "${customerId}-1"
    And HTTP stream "progress" field "$.status" should equal "PENDING"
    When I read the next SSE event from HTTP stream "progress"
    Then HTTP stream "progress" event type should equal "payment"
    And HTTP stream "progress" event ID should equal "${customerId}-2"
    And HTTP stream "progress" field "$.status" should equal "PROCESSING"
    When I read the next SSE event from HTTP stream "progress"
    Then HTTP stream "progress" event type should equal "payment"
    And HTTP stream "progress" event ID should equal "${customerId}-3"
    And HTTP stream "progress" field "$.status" should equal "AUTHORIZED"
    And HTTP stream "progress" should end after 3 records
    And the HTTP mock "authorize-payment" should have been called once
    When I select the HTTP response for "prepared"
    Then the HTTP response field "$.status" should equal "PENDING"

  @P50 @needs-authorization
  Scenario: Resume once after the first payment event without resubmitting the payment
    Given I generate a UUID as "customerId"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "authorize-payment" is enabled
    When I send an HTTP request to "POST /test/progress/${customerId}" using "requests/payment.json"
    Then the HTTP response status should be 201
    When I open HTTP stream "progress" to "GET /test/progress/${customerId}"
      | name   | value |
      | format | sse   |
    Then HTTP stream "progress" should deliver event "payment" with ID "${customerId}-1"
    And HTTP stream "progress" field "$.status" should equal "PENDING"
    And HTTP stream "progress" event ID should equal "${customerId}-1"
    When I cancel HTTP stream "progress"
    And I set the HTTP request headers
      | name          | value           |
      | Last-Event-ID | ${customerId}-1 |
    And I open HTTP stream "resumed" to "GET /test/progress/${customerId}"
      | name    | value |
      | format  | sse   |
      | records | 2     |
    Then the HTTP mock "authorize-payment" should not have been called
    When I send an HTTP request to "PUT /test/progress/${customerId}"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"
    When I read the next SSE event from HTTP stream "resumed"
    Then HTTP stream "resumed" event ID should equal "${customerId}-2"
    And HTTP stream "resumed" event type should equal "payment"
    And HTTP stream "resumed" field "$.status" should equal "PROCESSING"
    When I read the next SSE event from HTTP stream "resumed"
    Then HTTP stream "resumed" event ID should equal "${customerId}-3"
    And HTTP stream "resumed" event type should equal "payment"
    And HTTP stream "resumed" field "$.status" should equal "AUTHORIZED"
    And HTTP stream "resumed" should end after 2 records
    And the HTTP mock "authorize-payment" should have been called once

  @P51 @needs-transport
  Scenario: Verify the first export row while the rest is gated and then check the trailer
    Given I generate a UUID as "scope"
    When I open HTTP stream "export" to "GET /test/exports/${scope}?format=ndjson&gate=true"
      | name    | value  |
      | format  | ndjson |
      | first   | 2s     |
      | records | 3      |
    Then HTTP stream "export" header "Content-Type" should equal "application/x-ndjson"
    When I read the next NDJSON record from HTTP stream "export"
    Then HTTP stream "export" field "$.id" should equal "pay-1"
    And HTTP stream "export" field "$.label" should equal "café"
    When I send an HTTP request to "PUT /test/exports/${scope}"
    Then the HTTP response status should be 204
    And HTTP stream "export" field "$.id" should equal "pay-1"
    When I read the next NDJSON record from HTTP stream "export"
    Then HTTP stream "export" field "$.id" should equal "pay-2"
    And HTTP stream "export" field "$.status" should equal "DECLINED"
    When I read the next NDJSON record from HTTP stream "export"
    Then HTTP stream "export" field "$.id" should equal "pay-3"
    And HTTP stream "export" field "$.status" should equal "AUTHORIZED"
    And HTTP stream "export" should end after 3 records
    And HTTP stream "export" trailer "X-Record-Count" should equal "3"

  @P52 @needs-transport
  Scenario: Interleave two exports and cancel only the unfinished one
    Given I generate a UUID as "scope"
    When I open HTTP stream "partial" to "GET /test/exports/${scope}?format=ndjson&gate=true"
      | name   | value  |
      | format | ndjson |
    And I read the next NDJSON record from HTTP stream "partial"
    Then HTTP stream "partial" field "$.id" should equal "pay-1"
    When I open HTTP stream "filtered" to "GET /test/exports/${scope}?format=ndjson&status=AUTHORIZED"
      | name   | value  |
      | format | ndjson |
    And I read the next NDJSON record from HTTP stream "filtered"
    Then HTTP stream "filtered" field "$.id" should equal "pay-1"
    When I read the next NDJSON record from HTTP stream "filtered"
    Then HTTP stream "filtered" field "$.id" should equal "pay-3"
    And HTTP stream "partial" field "$.id" should equal "pay-1"
    When I cancel HTTP stream "partial"
    Then HTTP stream "filtered" field "$.id" should equal "pay-3"
    And HTTP stream "filtered" should end after 2 records
    And HTTP stream "filtered" trailer "X-Record-Count" should equal "2"

  @P53 @needs-transport
  Scenario: Compare a small CSV export with the exact text fixture
    Given I generate a UUID as "scope"
    When I send an HTTP request to "GET /test/exports/${scope}?format=csv"
    Then the HTTP response status should be 200
    And the HTTP response header "Content-Type" should equal "text/csv; charset=utf-8"
    And the HTTP response body should match "responses/export.txt"

  @P54 @needs-transport
  Scenario: Verify the trailer of an empty export
    Given I generate a UUID as "scope"
    When I open HTTP stream "empty" to "GET /test/exports/${scope}?format=ndjson&status=REFUNDED"
      | name   | value  |
      | format | ndjson |
    Then HTTP stream "empty" should end after 0 records
    And HTTP stream "empty" trailer "X-Record-Count" should equal "0"
