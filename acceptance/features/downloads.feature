@needs-transport
Feature: Check a large binary receipt without buffering the response

  @P55
  Scenario: Download the identity receipt and keep a named response available
    Given I name the next HTTP request "health"
    And I send an HTTP request to "GET /health"
    And I set the HTTP request headers
      | name            | value    |
      | Accept-Encoding | identity |
    When I download "GET /test/binary/receipt" within 2097152 encoded and 2097152 decoded bytes
    Then the HTTP download status should be 200
    And the HTTP download header "Content-Type" should equal "application/octet-stream"
    And the HTTP download header "Content-Disposition" should equal "attachment; filename=\"receipt.bin\""
    And the HTTP download "encoded" size should be 2097152 bytes
    And the HTTP download "decoded" size should be 2097152 bytes
    And the HTTP download "encoded" SHA-256 should equal "91d3beb88a9b2f778a6c44a1c53b63d3c79931845a9aef84b3fb414610bd1938"
    And the HTTP download "decoded" SHA-256 should equal "91d3beb88a9b2f778a6c44a1c53b63d3c79931845a9aef84b3fb414610bd1938"
    When I select the HTTP response for "health"
    And I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"
    Then the HTTP download "decoded" SHA-256 should equal "${receiptDigest}"
    And the HTTP response field "$.status" should equal "UP"

  @P56
  Scenario: Resume a receipt at a nonaligned offset and detect a range beyond EOF
    Given I set the HTTP request headers
      | name            | value           |
      | Accept-Encoding | gzip            |
      | Range           | bytes=0-1048574 |
    When I download "GET /test/binary/receipt" within 1048575 encoded and 1048575 decoded bytes
    Then the HTTP download status should be 206
    And the HTTP download header "Content-Range" should equal "bytes 0-1048574/2097152"
    And I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"
    And the HTTP download "decoded" SHA-256 should equal "d8222d77ac43a9391cb348ce3a3bb3c0221a4a666e907b5bc77de56a41f37848"
    Given I set the HTTP request headers
      | name  | value          |
      | Range | bytes=1048575- |
    When I download "GET /test/binary/receipt" within 1048577 decoded bytes
    Then the HTTP download status should be 206
    And the HTTP download header "Content-Range" should equal "bytes 1048575-2097151/2097152"
    And the HTTP download header "X-Receipt-SHA256" should equal "${receiptDigest}"
    And the HTTP download "decoded" SHA-256 should equal "cf478bc4aee081811ebd7e762a01c8c17331e70ebed5215bbfe482d5cb0d0612"
    Given I set the HTTP request headers
      | name  | value          |
      | Range | bytes=2097152- |
    When I download "GET /test/binary/receipt" within 0 decoded bytes
    Then the HTTP download status should be 416
    And the HTTP download header "Content-Range" should equal "bytes */2097152"
    And the HTTP download "decoded" size should be 0 bytes

  @P57
  Scenario: Measure the gzip payload and the expanded receipt independently
    Given I set the HTTP request headers
      | name            | value |
      | Accept-Encoding | gzip  |
    When I download "GET /test/binary/receipt" within 65536 encoded and 2097152 decoded bytes
    Then the HTTP download status should be 200
    And the HTTP download header "Content-Encoding" should equal "gzip"
    And I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"
    And the HTTP download "decoded" SHA-256 should equal "${receiptDigest}"
    And the HTTP download "decoded" size should be 2097152 bytes
    And the HTTP download "decoded" SHA-256 should equal "91d3beb88a9b2f778a6c44a1c53b63d3c79931845a9aef84b3fb414610bd1938"

  @P58
  Scenario: Let the transport negotiate and decompress the receipt
    When I download "GET /test/binary/receipt" within 2097152 decoded bytes
    Then the HTTP download status should be 200
    And the HTTP download encoded measurements should be unavailable
    And the HTTP download "decoded" size should be 2097152 bytes
    And the HTTP download "decoded" SHA-256 should equal "91d3beb88a9b2f778a6c44a1c53b63d3c79931845a9aef84b3fb414610bd1938"

  @P59
  Scenario: Cancel a binary receipt and read a fresh prefix
    Given I set the HTTP request headers
      | name            | value    |
      | Accept-Encoding | identity |
    When I attempt an HTTP request to "GET /test/binary/receipt" and cancel after 65536 body bytes
    Then the HTTP attempt should fail with "cancelled" during "body read"
    Given I set the HTTP request headers
      | name  | value      |
      | Range | bytes=0-31 |
    When I download "GET /test/binary/receipt" within 32 decoded bytes
    Then the HTTP download status should be 206
    And the HTTP download "decoded" SHA-256 should equal "630dcd2966c4336691125448bbb25b4ff412a49c732db2c8abc1b8581bd710dd"
