@needs-mocks
Feature: Inspect the request served by an inline HTTP mock

  @P29
  Scenario: Check both query values after routing on one of them
    Given I generate a UUID as "customerId"
    And the HTTP mock "probe" is enabled with definition
      """yaml
      provider: bank
      request:
        method: POST
        path: "/probe/${customerId}"
        headers: {X-Channel: mobile}
        cookies: {locale: pt-BR}
        query: {tag: trial}
        json: {amount: 1250, customerId: "${customerId}"}
      response:
        status: 201
        headers: {X-Receipt: "${customerId}"}
        cookies: {region: BR}
        json: {acceptedAmount: 1250}
      """
    And I set the HTTP request headers
      | name      | value  |
      | X-Channel | mobile |
    And I set the HTTP request cookies
      | name   | value |
      | locale | pt-BR |
    And I set the HTTP request query parameters
      | name | value   |
      | tag  | payment |
      | tag  | trial   |
    When I send an HTTP request to "POST ${env.BANK_URL}/probe/${customerId}" with body
      """json
      {"customerId":"${customerId}","amount":1250}
      """
    Then the HTTP response status should be 201
    And the HTTP response header "X-Receipt" should equal "${customerId}"
    And the HTTP response cookie "region" should equal "BR"
    And the HTTP mock "probe" should have been called once
    And the HTTP mock "probe" attempt 1 request body should be 67 bytes
    And the HTTP mock "probe" attempt 1 request body should be at least 67 bytes
    And the HTTP mock "probe" attempt 1 request body should be at most 67 bytes
    And the HTTP mock "probe" request should match "requests/bank-probe.yaml"
    And I save the HTTP mock "probe" request field "$.amount" as "capturedAmount"
    And the HTTP response field "$.acceptedAmount" should equal "${capturedAmount}"
    Given I set the HTTP request headers
      | name      | value  |
      | X-Channel | mobile |
    And I set the HTTP request cookies
      | name   | value |
      | locale | pt-BR |
    And I set the HTTP request query parameters
      | name | value |
      | tag  | other |
      | tag  | trial |
    When I send an HTTP request to "POST ${env.BANK_URL}/probe/${customerId}" with body
      """json
      {"customerId":"${customerId}","amount":1250}
      """
    Then the HTTP response status should be 201
    And the HTTP mock "probe" should have been called 2 times
    And the HTTP mock "probe" attempt 2 request body should be 67 bytes
    # Both probes had tag=trial. Only the first had the ordered pair payment, trial.
    And I save header "X-Channel" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "capturedChannel"
    And I save field "$.amount" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selectedAmount"
    And the HTTP response field "$.acceptedAmount" should equal "${selectedAmount}"

    Given the HTTP mock "receipt" is enabled
    When I send an HTTP request to "GET ${env.BANK_URL}/receipts/${customerId}"
    Then the HTTP response status should be 204
    And the HTTP mock "probe" should have been called before HTTP mock "receipt"

  @P43
  Scenario: Observe the first bank bytes before a delayed reply completes
    Given I generate a UUID as "probeId"
    And the HTTP mock "split" is enabled with definition
      """yaml
      provider: bank
      request: {method: GET, path: "/split/${probeId}"}
      response:
        status: 200
        bodyText: PAID
        dribble: {chunks: 2, duration: 800ms}
      """
    And I remove the HTTP request header "Accept-Encoding"
    When I send an HTTP request to "GET ${env.BANK_URL}/split/${probeId}"
    Then the HTTP response status should be 200
    And the HTTP response body should be 4 bytes
    And the HTTP response time for "first body byte" should be at most "700ms"
    And the HTTP response time for "completion" should be at least "750ms"
    And the HTTP mock "split" should have been called once
