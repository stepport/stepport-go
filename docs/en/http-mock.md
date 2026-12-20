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
Inspect [multipart parts](http-forms.md#capture) by attempt to compare
repeated files and fields independently of the MIME boundary.
Use [dribble](http-resilience.md#dribble) for bounded delivery in parts.

To supply just the response in a JSON or YAML Doc String, configure only the
provider and request for the named mock, as in [P13](../../acceptance/features/resilience.feature).
[P29](../../acceptance/features/mocks.feature) supplies a complete inline
definition under a new name.

<a id="inspection"></a>
## Check what arrived

Count calls served by this mock since activation, across all replies.
Use [a numeric count](http-observations.md#counts) for a variable number of calls.
An immediate negative check examines the journal at that moment.
Singular header, field, extraction and whole-request checks require exactly one call.
Use JSONPath or XPath for a body field. Saving a field preserves its type.

The [P29 fixture](../../acceptance/fixtures/requests/bank-probe.yaml)
checks both query values in order even though routing needs only one.
It uses [allowExtraFields](assertions.md) for unrelated headers. A request
fixture compares the method, escaped path, query, headers, cookies and body.
Query, header and cookie values are arrays of strings. Header keys use Go's
canonical spelling. The media type selects JSON or YAML decoding for the body.
Other bodies are text. Use synthetic data in mocks and journals.

Use [provider observations](http-observations.md#scope) to catch unexpected
traffic even on unrelated routes. To [inspect retries](http-observations.md#attempts),
check every call or select a unique request with a fixture. These steps do
not change which calls subsequent checks see.
Use [attempt numbers](http-observations.md#order) to check the request,
recorded status, headers, body or fault for a particular call. Compare
[two routes](http-observations.md#sequence) on one shared journal.

<a id="waiting"></a>
## Check asynchronous calls

Both [notification scenarios](../../acceptance/features/notifications.feature)
read the history since activation, including earlier calls. Specify a positive
duration such as `"2s"` or `"${window}"`. Only journal reads repeat.

After authorisation, stop as soon as at least one call appears. The next
step independently requires exactly one request.

```gherkin
Then the HTTP mock "notify-customer" should receive a call within "2s"
And the HTTP mock "notify-customer" request field "$.paymentId" should equal "${paymentId}"
```

After a decline, observe the full window. A call at any check fails the step.
The final read starts at or after the boundary to catch calls between polls.
A call already visible during that last read also counts.

```gherkin
Then the HTTP mock "notify-customer" should receive no calls for "2s"
```

A positive wait retries an empty journal, an interrupted or refused connection
and WireMock 502, 503 or 504 responses. An invalid or disabled journal fails
immediately. A negative wait fails on any read error because silence cannot
be established. To detect late duplicates, use an [exact count over a
window](http-observations.md#windows). See [timing and cancellation](assertions.md#wait).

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
