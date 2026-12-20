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

<a id="selection"></a>
## Know which response a step checks

In [P71](../../acceptance/features/reports.feature), the POST named
`submission` returns 202. Polling selects the final GET. These two
checks run back to back without a new request.

```gherkin
Then the HTTP response status for "submission" should be 202
And the HTTP response status should be 200
```

The first check looks up the exact name in this scenario. It leaves the
active response, pending options, attempt and history untouched, even on a
mismatch. A missing or still pending name fails with a selection error.
To inspect a different property, use `I select the HTTP response for "submission"`
first. That switches subsequent checks to the POST until another selection or send.
[Capture a field or header](http-captures.md) to reuse one value without
retaining a named response.

| Operation | Pending options and name | Active ordinary response and other results |
|---|---|---|
| Set headers, query, cookies or a name | Prepare the next operation | Unchanged |
| Send a buffered request, form or multipart body | Consume both | Select and record the completed response, including HTTP errors. Clear the previous attempt. |
| Make an explicit attempt | Consume both | Keep the attempt outcome. A completed reply becomes active and enters history. A transport failure leaves no active response and reserves no name. |
| Select by name or unique group status | Preserve both | Switch to the saved response and clear the attempt. No history entry. |
| Check a named status | Preserve both | No change. Names are unambiguous even when two statuses match. |
| [Read pages](http-pages.md) | Consume options, reject a name | Preserve the response, attempt and history. In P69 the creation still has status 201. |
| [Poll a Location](http-reports.md) | Consume options and name, reject query overrides | On success select and record only the terminal GET and clear the attempt. The named submission remains available. |
| [Send a concurrent group](http-concurrency.md) | Require no pending options or name | Record each named response in declaration order and select the last declared member. Replace the previous group and clear the attempt. |
| [Download](http-downloads.md) | Consume options, reject a name | Clear the response and attempt. Replace the download measurements separately. No history entry. |
| [Open a stream](http-streams.md#current) | Consume options, reject a pending request name | Clear the response and attempt. Track a separate cursor per stream name. No history entry. |
| Advance or inspect a stream | Preserve both | Reading advances only that stream. Checking the current type, ID or field does not read or change the ordinary response. |

Completed named responses stay selectable until the scenario ends. The latest
completed group, download and other open streams survive ordinary sends.
A new group or download replaces its own result. Each Examples row starts
fresh. See the [portable selection cases](../../spec/http-results.json).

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
