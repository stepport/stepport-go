<a id="overview"></a>
# Send HTTP requests

Register `httpclient.New()` with your [suite](design.md#standalone).
Start with a named endpoint in `stepport.yaml`. Keep credentials in the
environment and supply authentication through the appropriate header.

```yaml
httpclient:
  baseURL: "${env.APP_URL}"
  timeout: 5s
  followRedirects: false
  headers:
    Authorization: "Bearer ${env.PLAYGROUND_TOKEN}"
    X-Correlation-ID: "${uuid()}"
  endpoints:
    list-payments: {method: GET, path: /payments}
    get-payment: {method: GET, path: "/payments/${paymentId}", timeout: 2s}
```

Use the same send step with a method and a direct target such as
`"GET /health"` or `"GET https://example.org/health"`. Relative paths keep
the prefix in `baseURL`. Absolute URLs work without configuration. URL
credentials and fragments are rejected. Dynamic path values are escaped as
segment data. Supply dynamic query values through a table.

<a id="options"></a>
## Prepare one request

After [creating a payment](payments.md#run), use its scenario values.

```gherkin
Given I set the HTTP request query parameters
  | name       | value         |
  | customerId | ${customerId} |
  | status     | DECLINED      |
  | status     | AUTHORIZED    |
And I name the next HTTP request "search"
When I send an HTTP request to "list-payments"
Then the HTTP response status should be 200
When I send an HTTP request to "get-payment"
Then the HTTP response field "$.id" should equal "${paymentId}"
When I select the HTTP response for "search"
Then the HTTP response field "$[0].id" should equal "${paymentId}"
And the HTTP response time should be within "5s"
```

Headers, query parameters, cookies and the request name apply to the next
send only. Query rows replace existing values for the same key and retain
their order within it. Header names are case-insensitive and must be unique.
Use `I remove the HTTP request header "Authorization"` to omit a default.
Cookie names are case-sensitive and unique. A cookie table replaces the
default Cookie header. There is no automatic cookie jar. See the
[cookie example](../../acceptance/features/transport.feature) and
[body formats](resources.md#formats) for files and Doc Strings.

Configured headers apply only to the exact scheme and host, including the
port, of `baseURL`. Explicit request headers go to the selected target.
Redirects are off by default. Enable `followRedirects` globally or for one
endpoint. Only same-origin redirects without URL credentials are followed.
Other redirects remain visible as responses. The client stops a redirect
loop after ten requests. A positive endpoint timeout overrides the suite
timeout, which defaults to five seconds.

Check [headers, cookies and OpenAPI responses](http-semantics.md),
[follow cursor pages](http-pages.md), [poll a report](http-reports.md)
or [send concurrent requests](http-concurrency.md).

<a id="response"></a>
## Inspect a response

Use a [stream](http-streams.md) for live records or a [download](http-downloads.md)
to check a file incrementally. Both use a single GET without redirects or
automatic retries. [Form submissions](http-forms.md) use the normal response
and history checks below.

A send selects its response. Names are unique within the scenario.
Selecting a named response makes it active again without resending anything.
Response time includes redirects and reading the body. The limit is inclusive.
`httpclient.History(ctx)` returns a copy of the completed exchanges in order,
with name, method, endpoint name, status and elapsed time. It omits direct
URLs, headers and bodies. Only named responses are retained after later sends.
Use [HTTP measurements](http-measurements.md#client) to check the selected
body size, delivery milestones and read duration.

Header and cookie comparisons require exactly one value for the given name.
An empty body means zero bytes. Buffered responses are limited to 1 MiB. Choose the
[expectation](assertions.md) by fixture extension.

- JSON and YAML fixtures compare decoded values. JSON is the default response
  format. YAML media types and `+yaml` enable YAML decoding and JSONPath.
- XML fixtures compare expanded names, attributes and ordered children.
  Prefixes, attribute order, comments and formatting between child elements
  do not matter. Text in leaves and mixed content is exact.
  `xml:space="preserve"` keeps indentation.
- Text fixtures compare exact UTF-8 including line endings.

Use [explicit attempts](http-resilience.md#attempts) to assert a timeout,
cancellation, disconnect or short read and then continue the scenario.

Use synthetic values. Keep literal secrets out of features and names, since
runners can display the original step text.
