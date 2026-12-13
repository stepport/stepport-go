<a id="overview"></a>
# Mock an HTTP dependency

Register `httpmock.New()` in the [suite](design.md#standalone). Point the
application at the same WireMock instance that the tests control. In the
[payment setup](payments.md#run), the application reaches the customer service
over the Compose network and the test uses its published loopback port.

```yaml
fixtures: fixtures
httpmock:
  providers:
    customer: {type: wiremock, url: "${env.CUSTOMER_URL}"}
  mocks:
    get-customer: {file: mocks/get-customer.yaml}
    customer-recovers:
      provider: customer
      request: {method: GET, path: "/customers/${customerId}"}
      responses:
        - {status: 503}
        - {status: 200, json: {id: "${customerId}"}}
```

The [file](../../acceptance/fixtures/mocks/get-customer.yaml) contains one
definition. Use a literal JSON or YAML path under the fixture root. Enable
just one of these routes at a time. Each scenario has its own mock names.
The following steps use the bank and endpoint in the
[runnable configuration](../../acceptance/stepport.yaml).

```gherkin
Given I generate a UUID as "customerId"
And the HTTP mock "customer-recovers" is enabled
And the HTTP mock "authorize-payment" is enabled
When I send an HTTP request to "create-payment" using "requests/payment.json"
Then the HTTP response status should be 201
And the HTTP mock "customer-recovers" should have been called 2 times
And the HTTP mock "authorize-payment" should have been called once
```

<a id="routing"></a>
## Choose a response

The provider uses the method and path, plus any configured `headers`,
`query` and `cookies` string pairs. Each pair requires a matching value.
For a repeated query key, one matching value suffices. Use `json` for a
structural JSON pattern or `bodyText` for exact text. Resolve placeholders
when enabling the mock. Supply raw path parameters as in the
[HTTP client](http-client.md). An inserted slash becomes `%2F`.

Use `response` for a single reply or `responses` for a sequence.
After the last entry, further calls keep receiving that reply.
Each reply requires a numeric `status` and accepts string-valued `headers`
and `cookies`. Choose at most one of `json`, `bodyText` and `bodyFile`.
JSON and YAML body files produce JSON. XML and text keep their own formats.
An explicit Content-Type overrides the default. Use `delay: 250ms` for a
delay in whole milliseconds. For a connection failure, use
`fault: connectionReset` or `fault: emptyResponse` with only an optional delay.

To supply just the response in a JSON or YAML Doc String, configure only the
provider and request for the named mock, as in [P13](../../acceptance/features/resilience.feature).
[P29](../../acceptance/features/mocks.feature) supplies a complete inline
definition under a new name.

<a id="inspection"></a>
## Check what arrived

Count calls served by this mock since activation, across all replies.
An immediate negative check examines the journal at that moment.
Header, field, extraction and whole-request checks require exactly one call.
Use JSONPath or XPath for a body field. Saving a field preserves its type.

The [P29 fixture](../../acceptance/fixtures/requests/bank-probe.yaml)
checks both query values in order even though routing needs only one.
It uses [allowExtraFields](assertions.md) for unrelated headers. A request
fixture compares the method, escaped path, query, headers, cookies and body.
Query, header and cookie values are arrays of strings. Header keys use Go's
canonical spelling. The media type selects JSON or YAML decoding for the body.
Other bodies are text. Use synthetic data in mocks and journals.

<a id="isolation"></a>
## Keep scenarios isolated

Use dedicated WireMock instances with request journals enabled, sufficient
retention and no concurrent traffic on matching routes. IDs isolate ownership,
but overlapping routes can serve another caller. A journal that has evicted
calls can undercount. Finish background work before ending a scenario.

StepPort removes its mappings and their recorded events, including on failure.
It never resets an instance. An unavailable, malformed or oversized journal
(over 4 MiB per mapping lookup) fails inspection and can leave events behind.
Check the reported cleanup error before reusing the instance.
