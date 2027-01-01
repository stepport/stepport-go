<a id="overview"></a>
# Find a step by task

Start with the question your test needs to answer. For [your first scenario](getting-started.md),
send the request and check the status and body. For a payment you may want to find out
whether [the bank received unexpected traffic](#provider), [a notification arrived twice](#window)
or [the application retried a lookup too soon](#spacing).

Each row shows the step ID and an English example. Use the example text after a Gherkin keyword.
Expand a step below the table to copy its full Data Table or Doc String.
Follow the link and find the **P** tag in the feature for the setup.
In [VS Code](snippets.md), prefix the ID with `sp-` and replace its dot with
a hyphen. See the [patterns](../../spec/steps.json) and [grammar](design.md#grammar)
when changing arguments.

The CLI starts with 99 built-in steps. Add [storage](#storage),
[messaging](#messaging) and [S3](#objects) steps for offline use. Register the extensions
and [custom steps](core.md#existing) in your Go suite.

- [Essential requests](#essential)
- [Component tests](#component)
- [Reliability](#reliability)
- [Specialized HTTP](#specialized)
- [Redis and PostgreSQL](#storage)
- [RabbitMQ](#messaging)
- [AWS S3](#objects)

<a id="cli"></a>
## Search from the terminal

Use a CLI built from this revision. The published v0.5.0 predates `steps`.
For example, run `go install ./cmd/stepport` at the repository root with
Go 1.26.12 or a newer 1.26 patch and put the Go binary directory on your
PATH. Installation may download dependencies. Once installed, these commands
work offline from any directory, even without a checkout or configuration.

```sh
stepport steps --help
stepport steps
stepport steps retry
stepport steps response time
stepport steps duplicate notifications
stepport steps --family window
stepport steps --id httpmock.windowExact
stepport steps httpclient.headers
```

Use English words in any order. Each word must match part of an ID, family,
keyword, pattern, purpose or [snippet prefix](snippets.md#format). Search
ignores case and shows **all** matches in guide order. For example, compare
retry status with [retry spacing](#spacing), or [total response time](#total)
with [time to the first body byte](#phase-time).

Use the exact, case-sensitive family name or step ID for a direct lookup.
An ID works with or without `--id`. Copy the example after a Gherkin keyword,
including any table or Doc String. Check the family guidance first. A step
can depend on a configured mock, a selected response or an earlier capture.

To detect a duplicate notification, activate its mock before the action.
All three checks count calls since activation.

| Question | Step | Earliest success |
|---|---|---|
| Has it arrived once so far? | [httpmock.once](#count) | One read now |
| Has it arrived by the deadline? | [httpmock.eventually](#arrival) | First observed call |
| Did it arrive exactly once throughout the window? | [httpmock.windowExact](#window) | Final read at the end of the window |

The command exits with 0 for matches or help, 1 for no matches, an unknown
ID or family, or an output error, and 2 for invalid arguments. Diagnostics
go to standard error without repeating your query.

<a id="storage"></a>
## Choose a storage check

Use the [CLI from this revision](#cli). The v0.6.0 release predates
`--catalogue`. Pass one name or both, once each. Use `--id` to copy
a complete example and see the required Go registration.

```sh
stepport steps --catalogue redis --family cache
stepport steps --catalogue postgresql --family query
stepport steps --catalogue redis,postgresql --id redis.waitMatch
stepport steps --catalogue redis --catalogue postgresql --id postgresql.rows
```

| Task | Family | Step IDs |
|---|---|---|
| Check payment replay and original expiry | [cache](redis.md#read) | `redis.record` |
| Check absence, presence or content now | [cache](redis.md#records) | `redis.absent`, `redis.present`, `redis.match` |
| Wait for absence, presence or content | [cache](redis.md#wait) | `redis.waitAbsent`, `redis.waitPresent`, `redis.waitMatch` |
| Check one row or a complete result | [query](postgresql.md#rows) | `postgresql.row`, `postgresql.rows` |
| Wait for the complete result | [query](postgresql.md#rows) | `postgresql.wait` |
| Save a field from the last verified value without another read | cache or query | `redis.capture`, `postgresql.capture` |

Use the same selection for [snippets](snippets.md#storage) and
[offline checks](check.md#storage). Execute the feature in a
[registered Go suite](persistence-adoption.md#prepare).

<a id="messaging"></a>
## Observe events or send a RabbitMQ command

Use the [CLI from this checkout](#cli) for the five forms in the
`messaging` family. The v0.7.0 CLI predates this catalogue. Select each
name once, using commas or repeated flags. The order of names does
not change the guide.

```sh
stepport steps --catalogue rabbitmq --family messaging
stepport steps --catalogue rabbitmq command
stepport steps --catalogue rabbitmq --id rabbitmq.capture
stepport steps --catalogue rabbitmq --catalogue redis,postgresql --id rabbitmq.send
```

| Step ID | When to use it |
|---|---|
| `rabbitmq.observe` | Start a read-only observer before triggering the action. |
| `rabbitmq.match` | Wait for one delivery that matches the route and event fixture. More matches are possible. |
| `rabbitmq.count` | Check absence or detect duplicates over the whole window from observer readiness. |
| `rabbitmq.capture` | Save one non-null field from the uniquely verified delivery without another read. |
| `rabbitmq.send` | Publish one command to a named destination. Verify the consumer effect separately. |

Use the same names for [snippets](snippets.md#messaging) and
[offline checks](check.md#messaging). In the [Go suite](rabbitmq-adoption.md#overview),
register `rabbitmq.New` for observations or `rabbitmq.NewPublisher` for
commands. Add `WithObserver` to the publisher for both capabilities.

<a id="objects"></a>
## Check an S3 object by name

Use the CLI from this checkout to inspect the `objects` family offline.

```sh
stepport steps --catalogue s3 --family objects
stepport steps --catalogue s3 aws digest
stepport steps --catalogue s3 --id s3.present
stepport steps --catalogue s3 --id s3.absent
stepport steps --catalogue s3 --id s3.match
stepport steps --catalogue s3 --id s3.waitMatch
stepport steps --catalogue s3 --id s3.capture
```

| Step ID | Example | Scenario |
|---|---|---|
| `s3.present` | `the S3 object "report" should be present` | [P99](../../acceptance/s3/features/reports.feature) |
| `s3.absent` | `the S3 object "report" should be absent` | [P100, P101, P105](../../acceptance/s3/features/reports.feature) |
| `s3.absent` | `the S3 object "expiring" should be absent` | [P105](../../acceptance/s3/features/reports.feature) |
| `s3.match` | `the S3 object "report" should match "report.json"` | [P100, P104](../../acceptance/s3/features/reports.feature) |
| `s3.match` | `the S3 object "report" should match "populated.json"` | [P102](../../acceptance/s3/features/reports.feature) |
| `s3.match` | `the S3 object "next" should match "three.json"` | [P105](../../acceptance/s3/features/reports.feature) |
| `s3.waitMatch` | `the S3 object "report" should match "report.json" within "3s"` | [P103](../../acceptance/s3/features/reports.feature) |
| `s3.waitMatch` | `the S3 object "report" should match "populated.json" within "3s"` | [P105](../../acceptance/s3/features/reports.feature) |
| `s3.capture` | `I save the S3 object "report" field "$.body.id" as "objectReportId"` | [P104, P105](../../acceptance/s3/features/reports.feature) |
| `s3.capture` | `I save the S3 object "report" field "$.metadata['report-id']" as "metadataReportId"` | [P104](../../acceptance/s3/features/reports.feature) |

[Register each binding](s3.md#bindings) in Go. `s3.present`, `s3.absent`
and `s3.match` read the exact key once. Absence applies only at the time of the read.
Only [`s3.waitMatch`](s3.md#wait) retries after confirmed absence.
Both [comparisons](s3.md#match) check all fields from the first complete response.
After either comparison, [capture](s3.md#capture) saves one field
without another read. Use `--catalogue s3`
for [snippets](snippets.md#objects) and [offline checks](check.md#objects).

<a id="essential"></a>
## Essential requests

- [Send a request](#send)
- [Prepare the next request](#options)
- [Check the selected response](#result)
- [Reuse an ID or header](#values)

<a id="send"></a>
### Send a request

Use a configured endpoint or a method and path. Choose a file to reuse a body or a Doc String to keep it in the feature. The inline example deliberately sends a zero amount to test rejection. [Guide](http-client.md#overview)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Send a request without a body to an endpoint or method and URL.<br>`httpclient.send` | `I send an HTTP request to "GET /health"`<br>[P55](../../acceptance/features/downloads.feature) |
| Send a fixture to an endpoint or method and URL.<br>`httpclient.sendFile` | `I send an HTTP request to "create-payment" using "requests/payment.json"`<br>[P01](../../acceptance/features/authorization.feature) |
| Send a typed Doc String to an endpoint or method and URL.<br>`httpclient.sendInline` | `I send an HTTP request to "create-payment" with body`<br>[P05 · Doc String (json)](../../acceptance/features/validation.feature) |

<details>
<summary>httpclient.sendInline · Doc String (json)</summary>

```gherkin
When I send an HTTP request to "create-payment" with body
  """json
  {"customerId":"${customerId}","amount":0,"currency":"BRL"}
  """
```

</details>

Related · [Prepare the next request](#options) · [Check the selected response](#result)

<!-- /steps -->

<a id="options"></a>
### Prepare the next request

These options apply to one send. A removed header stays absent for that send even if it has a default. Keep repeated query entries in order. [Guide](http-client.md#options)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Set headers for the next request with a name and value table.<br>`httpclient.headers` | `I set the HTTP request headers`<br>[P29 · Table](../../acceptance/features/mocks.feature) |
| Omit a default header on the next send.<br>`httpclient.removeHeader` | `I remove the HTTP request header "Authorization"`<br>[P67](../../acceptance/features/semantics.feature) |
| Supply one or more values per key on the next send.<br>`httpclient.query` | `I set the HTTP request query parameters`<br>[P29 · Table](../../acceptance/features/mocks.feature) |
| Supply a name and value table of request cookies.<br>`httpclient.cookies` | `I set the HTTP request cookies`<br>[P29 · Table](../../acceptance/features/mocks.feature) |

<details>
<summary>httpclient.headers · Table</summary>

```gherkin
And I set the HTTP request headers
  | name | value |
  | X-Channel | mobile |
```

</details>

<details>
<summary>httpclient.query · Table</summary>

```gherkin
And I set the HTTP request query parameters
  | name | value |
  | tag | payment |
  | tag | trial |
```

</details>

<details>
<summary>httpclient.cookies · Table</summary>

```gherkin
And I set the HTTP request cookies
  | name | value |
  | locale | pt-BR |
```

</details>

Related · [Send a request](#send) · [Submit a form and inspect its parts](#forms)

<!-- /steps -->

<a id="result"></a>
### Check the selected response

Check the status first. Compare one value for a focused rule or use a fixture for the whole body. These checks read the selected response without sending a new request. [Guide](http-client.md#response)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Check the selected HTTP status.<br>`httpclient.status` | `the HTTP response status should be 201`<br>[P01](../../acceptance/features/authorization.feature) |
| Compare a single response header value.<br>`httpclient.header` | `the HTTP response header "Location" should equal "/health"`<br>[P22](../../acceptance/features/transport.feature) |
| Compare one JSONPath or XPath result with a literal or placeholder.<br>`httpclient.field` | `the HTTP response field "$.status" should equal "DECLINED"`<br>[P02](../../acceptance/features/authorization.feature) |
| Compare the selected structured or text response with a fixture.<br>`httpclient.body` | `the HTTP response body should match "responses/payment-created.json"`<br>[P01](../../acceptance/features/authorization.feature) |
| Require a zero-byte response body.<br>`httpclient.empty` | `the HTTP response body should be empty`<br>[P20](../../acceptance/features/lifecycle.feature) |

Related · [Revisit a named response](#history) · [Measure the response body](#response-size) · [Inspect repeated headers and cookies](#metadata)

<!-- /steps -->

<a id="values"></a>
### Reuse an ID or header

Generate a fresh value for this scenario or save one field or header from the selected response. Reuse a saved value with a placeholder such as `${paymentId}`. [Guide](resources.md#expressions)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Save a version 4 UUID in scenario state.<br>`context.uuid` | `I generate a UUID as "customerId"`<br>[P01](../../acceptance/features/authorization.feature) |
| Save one JSONPath or XPath result in scenario state.<br>`httpclient.save` | `I save the HTTP response field "$.id" as "paymentId"`<br>[P01](../../acceptance/features/authorization.feature) |
| Save the only value of a selected response header without changing request defaults.<br>`httpclient.saveHeader` | `I save the HTTP response header "ETag" as "validator"`<br>[P77](../../acceptance/features/concurrency.feature) |

Related · [Check the selected response](#result) · [Capture from a filtered request](#capture)

<!-- /steps -->

<a id="component"></a>
## Component tests

- [Revisit a named response](#history)
- [Set up a dependency](#mocks)
- [Count calls now](#count)
- [Inspect a single request](#one)
- [Check every outgoing request](#every)
- [Capture from a filtered request](#capture)
- [Detect traffic on the wrong route](#provider)

<a id="history"></a>
### Revisit a named response

Name a request before sending it. Check its status by name to keep using the active response. Select the saved response to inspect its other properties. Neither operation sends another request. [Guide](http-client.md#selection)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Assign a unique name to the next request.<br>`httpclient.name` | `I name the next HTTP request "health"`<br>[P55](../../acceptance/features/downloads.feature) |
| Select a completed request by its scenario-local name.<br>`httpclient.select` | `I select the HTTP response for "health"`<br>[P55](../../acceptance/features/downloads.feature) |
| Check a named response without changing the selected result or sending another request.<br>`httpclient.namedStatus` | `the HTTP response status for "submission" should be 202`<br>[P71](../../acceptance/features/reports.feature) |

Related · [Check the selected response](#result) · [Check all pages of a result](#pages) · [Wait for an asynchronous report](#reports) · [Compare concurrent requests](#concurrent)

<!-- /steps -->

<a id="mocks"></a>
### Set up a dependency

Enable a configured mock, supply a reply or define the whole interaction. The inline reply below deliberately serves malformed JSON. Check the outgoing request separately. [Guide](http-mock.md#routing)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Enable a configured mock for this scenario.<br>`httpmock.enable` | `the HTTP mock "get-customer" is enabled`<br>[P01](../../acceptance/features/authorization.feature) |
| Supply a response Doc String for a configured request.<br>`httpmock.enableInline` | `the HTTP mock "broken-bank" is enabled with response`<br>[P13 · Doc String (json)](../../acceptance/features/resilience.feature) |
| Enable a complete mock from a JSON or YAML Doc String.<br>`httpmock.define` | `the HTTP mock "probe" is enabled with definition`<br>[P29 · Doc String (yaml)](../../acceptance/features/mocks.feature) |

<details>
<summary>httpmock.enableInline · Doc String (json)</summary>

```gherkin
And the HTTP mock "broken-bank" is enabled with response
  """json
  {"status":200,"headers":{"Content-Type":"application/json"},"bodyText":"{"}
  """
```

</details>

<details>
<summary>httpmock.define · Doc String (yaml)</summary>

```gherkin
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
```

</details>

Related · [Count calls now](#count) · [Detect traffic on the wrong route](#provider)

<!-- /steps -->

<a id="count"></a>
### Count calls now

Use `call count should equal` for any nonnegative integer, including zero. The negative form, `once` and `times` (two or more) also count calls since activation in one read. Use a window to catch a later duplicate. [Guide](http-observations.md#counts)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Check that the active mock has served no requests so far.<br>`httpmock.none` | `the HTTP mock "authorize-payment" should not have been called`<br>[P03](../../acceptance/features/authorization.feature) |
| Check that the active mock served exactly one request.<br>`httpmock.once` | `the HTTP mock "authorize-payment" should have been called once`<br>[P01](../../acceptance/features/authorization.feature) |
| Check the exact number of requests served by the active mock.<br>`httpmock.count` | `the HTTP mock "customer-recovers" should have been called 2 times`<br>[P10](../../acceptance/features/resilience.feature) |
| Check the current call count once, including zero and one.<br>`httpmock.countExact` | `the HTTP mock "authorize-payment" call count should equal 1`<br>[P69](../../acceptance/features/pages.feature) |

Related · [Catch a late duplicate](#window) · [Wait for a call or for silence](#arrival) · [Detect traffic on the wrong route](#provider)

<!-- /steps -->

<a id="one"></a>
### Inspect a single request

Each check requires exactly one call to the active mock. Two matching calls fail even when their contents are identical. [Guide](http-mock.md#inspection)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Compare a single header value on the only recorded request.<br>`httpmock.header` | `the HTTP mock "authorize-payment" request header "X-Correlation-ID" should equal "${traceId}"`<br>[P04](../../acceptance/features/authorization.feature) |
| Compare one JSONPath or XPath result from the only recorded request.<br>`httpmock.field` | `the HTTP mock "authorize-payment" request field "$.customerId" should equal "${customerId}"`<br>[P04](../../acceptance/features/authorization.feature) |
| Compare the only recorded request with a JSON or YAML fixture.<br>`httpmock.request` | `the HTTP mock "probe" request should match "requests/bank-probe.yaml"`<br>[P29](../../acceptance/features/mocks.feature) |
| Save one JSONPath or XPath result from the only recorded request.<br>`httpmock.save` | `I save the HTTP mock "probe" request field "$.amount" as "capturedAmount"`<br>[P29](../../acceptance/features/mocks.feature) |

Related · [Check every outgoing request](#every) · [Capture from a filtered request](#capture) · [Count calls now](#count)

<!-- /steps -->

<a id="every"></a>
### Check every outgoing request

Require at least one call and check every matching request. A fixture can cover several headers at once. Verify the exact number of calls separately. [Guide](http-observations.md#attempts)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Require one exact header value on every request to this mock.<br>`httpmock.everyHeader` | `every request to HTTP mock "customer-recovers" should have header "X-Correlation-ID" equal to "${traceId}"`<br>[P10](../../acceptance/features/resilience.feature) |
| Require the header to be absent on every request to this mock.<br>`httpmock.omitHeader` | `every request to HTTP mock "customer-recovers" should omit header "Authorization"`<br>[P10](../../acceptance/features/resilience.feature) |
| Compare every request to this mock with a JSON or YAML fixture.<br>`httpmock.everyRequest` | `every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"`<br>[P10](../../acceptance/features/resilience.feature) |

Related · [Inspect a single request](#one) · [Count calls now](#count) · [Inspect a particular retry](#attempts)

<!-- /steps -->

<a id="capture"></a>
### Capture from a filtered request

The fixture must select exactly one request. Each capture runs its own selection. A missing or ambiguous match fails. [Guide](http-observations.md#attempts)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Save a single header value from the only request matching a fixture.<br>`httpmock.saveHeaderMatching` | `I save header "X-Channel" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "capturedChannel"`<br>[P29](../../acceptance/features/mocks.feature) |
| Save one JSONPath or XPath result from the only request matching a fixture.<br>`httpmock.saveFieldMatching` | `I save field "$.amount" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selectedAmount"`<br>[P29](../../acceptance/features/mocks.feature) |

Related · [Inspect a single request](#one) · [Reuse an ID or header](#values)

<!-- /steps -->

<a id="provider"></a>
### Detect traffic on the wrong route

Start observing before the action. Silence covers all new traffic, including requests that missed the mock. No unmatched requests also passes on an idle provider. Serving only one named mock requires traffic. [Guide](http-observations.md#scope)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Take a baseline of all requests on a dedicated provider.<br>`httpmock.observe` | `I start observing HTTP provider "bank"`<br>[P04](../../acceptance/features/authorization.feature) |
| Require no new requests since observation started.<br>`httpmock.silent` | `the HTTP provider "bank" should have received no requests`<br>[P71](../../acceptance/features/reports.feature) |
| Require every new request to match a mapping.<br>`httpmock.matched` | `the HTTP provider "bank" should have no unmatched requests`<br>[P04](../../acceptance/features/authorization.feature) |
| Require one or more new requests, all served by the named mock.<br>`httpmock.only` | `the HTTP provider "bank" should have served only HTTP mock "authorize-payment"`<br>[P04](../../acceptance/features/authorization.feature) |

Related · [Count calls now](#count) · [Check every outgoing request](#every)

<!-- /steps -->

<a id="reliability"></a>
## Reliability

- [Wait for a call or for silence](#arrival)
- [Catch a late duplicate](#window)
- [Inspect a particular retry](#attempts)
- [Measure the response body](#response-size)
- [Measure a recorded request](#request-size)
- [Limit the total response time](#total)
- [Locate a slow response phase](#phase-time)
- [Measure provider service time](#service-time)
- [Measure time between retry starts](#spacing)
- [Check a client transport failure](#transport)

<a id="arrival"></a>
### Wait for a call or for silence

Calls count from activation. A visible call can end a positive wait immediately. Silence requires the full duration. Neither check repeats the action. [Guide](http-mock.md#waiting)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Wait for at least one call since activation.<br>`httpmock.eventually` | `the HTTP mock "notify-customer" should receive a call within "2s"`<br>[P14](../../acceptance/features/notifications.feature) |
| Require zero calls since activation through the end of the observation window.<br>`httpmock.never` | `the HTTP mock "notify-customer" should receive no calls for "2s"`<br>[P15](../../acceptance/features/notifications.feature) |

Related · [Catch a late duplicate](#window) · [Count calls now](#count)

<!-- /steps -->

<a id="window"></a>
### Catch a late duplicate

To catch a second notification, require exactly one call over a window. Each step starts its own positive duration and counts from activation. Exact and maximum counts need the entire window to pass. A minimum can pass early. Bounds include the limit. [Guide](http-observations.md#windows)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Require an exact number of calls since activation through the final read.<br>`httpmock.windowExact` | `the HTTP mock "notify-customer" call count over "2s" should equal 1`<br>[P14](../../acceptance/features/notifications.feature) |
| Stop when the minimum number of calls since activation is observed.<br>`httpmock.windowMinimum` | `the HTTP mock "notify-customer" call count over "2s" should be at least 1`<br>[P14](../../acceptance/features/notifications.feature) |
| Limit the number of calls since activation through the final read.<br>`httpmock.windowMaximum` | `the HTTP mock "notify-customer" call count over "2s" should be at most 0`<br>[P15](../../acceptance/features/notifications.feature) |

Related · [Count calls now](#count) · [Wait for a call or for silence](#arrival)

<!-- /steps -->

<a id="attempts"></a>
### Inspect a particular retry

Number attempts from one using observable order. Check the recorded reply separately from the application outcome. For two mocks on one provider, every call to the first must finish before the second starts. [Guide](http-observations.md#order)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Compare the request for one attempt with a JSON or YAML fixture.<br>`httpmock.attemptRequest` | `the HTTP mock "customer-recovers" attempt 2 request should match "requests/customer-lookup.yaml"`<br>[P10](../../acceptance/features/resilience.feature) |
| Check the status recorded for one attempt, starting at one.<br>`httpmock.attemptStatus` | `the HTTP mock "customer-recovers" attempt 1 should have recorded status 503`<br>[P10](../../acceptance/features/resilience.feature) |
| Check one response header value recorded for this attempt.<br>`httpmock.attemptHeader` | `the HTTP mock "customer-recovers" attempt 2 should have recorded header "Content-Type" equal to "application/json"`<br>[P10](../../acceptance/features/resilience.feature) |
| Compare the recorded response body for one attempt with a fixture.<br>`httpmock.attemptBody` | `the HTTP mock "customer-recovers" attempt 2 recorded body should match "responses/customer.json"`<br>[P10](../../acceptance/features/resilience.feature) |
| Check the transport fault recorded for one attempt.<br>`httpmock.attemptFault` | `the HTTP mock "broken-bank" attempt 1 should have recorded fault "emptyResponse"`<br>[P32](../../acceptance/features/resilience.feature) |
| Require all calls to the first mock to precede all calls to the second on one provider.<br>`httpmock.before` | `the HTTP mock "probe" should have been called before HTTP mock "receipt"`<br>[P29](../../acceptance/features/mocks.feature) |

Related · [Check every outgoing request](#every) · [Measure provider service time](#service-time) · [Measure time between retry starts](#spacing) · [Check a client transport failure](#transport)

<!-- /steps -->

<a id="response-size"></a>
### Measure the response body

Use an exact byte count or an inclusive minimum or maximum on the selected response. Count body bytes read by the client. With automatic decompression this can differ from Content-Length. [Guide](http-measurements.md#client)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Check the exact number of body bytes read by the client.<br>`httpclient.size` | `the HTTP response body should be 5 bytes`<br>[P33](../../acceptance/features/transport.feature) |
| Check the inclusive minimum size of the selected response body.<br>`httpclient.sizeMinimum` | `the HTTP response body should be at least 4 bytes`<br>[P33](../../acceptance/features/transport.feature) |
| Check the inclusive maximum size of the selected response body.<br>`httpclient.sizeMaximum` | `the HTTP response body should be at most 4 bytes`<br>[P33](../../acceptance/features/transport.feature) |

Related · [Measure a recorded request](#request-size) · [Verify a binary download](#downloads) · [Check the selected response](#result)

<!-- /steps -->

<a id="request-size"></a>
### Measure a recorded request

Choose the attempt starting at one. Compare the captured body in bytes with an exact value or an inclusive minimum or maximum. Missing data fails even when expecting zero. [Guide](http-measurements.md#provider)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Check the exact number of request body bytes captured by the provider.<br>`httpmock.attemptSize` | `the HTTP mock "probe" attempt 1 request body should be 67 bytes`<br>[P29](../../acceptance/features/mocks.feature) |
| Require a minimum number of captured request body bytes.<br>`httpmock.attemptSizeMinimum` | `the HTTP mock "probe" attempt 1 request body should be at least 67 bytes`<br>[P29](../../acceptance/features/mocks.feature) |
| Limit the number of captured request body bytes.<br>`httpmock.attemptSizeMaximum` | `the HTTP mock "probe" attempt 1 request body should be at most 67 bytes`<br>[P29](../../acceptance/features/mocks.feature) |

Related · [Measure the response body](#response-size) · [Inspect a particular retry](#attempts)

<!-- /steps -->

<a id="total"></a>
### Limit the total response time

Use a positive duration such as `2s` for an inclusive upper limit through the end of the selected response body. [Guide](http-measurements.md#client)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Check total time through reading the selected response.<br>`httpclient.elapsed` | `the HTTP response time should be within "5s"`<br>[P28](../../acceptance/features/transport.feature) |

Related · [Locate a slow response phase](#phase-time) · [Check a client transport failure](#transport)

<!-- /steps -->

<a id="phase-time"></a>
### Locate a slow response phase

Compare the selected response against an inclusive minimum or maximum using a nonnegative duration such as `250ms`. Choose `first response byte`, `headers`, `first body byte`, `body read` or `completion`. Only `body read` starts at the headers. A missing sample fails. [Guide](http-measurements.md#client)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Check the inclusive minimum for a response milestone or body read duration.<br>`httpclient.timeMinimum` | `the HTTP response time for "first body byte" should be at least "300ms"`<br>[P34](../../acceptance/features/transport.feature) |
| Check the inclusive maximum for a response milestone or body read duration.<br>`httpclient.timeMaximum` | `the HTTP response time for "headers" should be at most "250ms"`<br>[P34](../../acceptance/features/transport.feature) |

Related · [Limit the total response time](#total) · [Measure provider service time](#service-time)

<!-- /steps -->

<a id="service-time"></a>
### Measure provider service time

Use the recorded duration of a completed attempt, starting with attempt one. Both limits are inclusive and use nonnegative whole milliseconds, such as `50ms` or `2s`. A configured delay alone proves nothing about the observed duration. [Guide](http-measurements.md#provider)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Require a minimum service duration recorded by the provider.<br>`httpmock.serviceMinimum` | `the HTTP mock "customer-recovers" attempt 1 service time should be at least "50ms"`<br>[P10](../../acceptance/features/resilience.feature) |
| Limit the service duration recorded by the provider.<br>`httpmock.serviceMaximum` | `the HTTP mock "customer-recovers" attempt 1 service time should be at most "2s"`<br>[P10](../../acceptance/features/resilience.feature) |

Related · [Measure time between retry starts](#spacing) · [Locate a slow response phase](#phase-time) · [Inspect a particular retry](#attempts)

<!-- /steps -->

<a id="spacing"></a>
### Measure time between retry starts

From attempt two, compare consecutive starts on the same provider clock. Measure from the previous start even if the requests overlap and their order is known. Minimum and maximum are inclusive and require nonnegative whole milliseconds. [Guide](http-measurements.md#provider)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Require a minimum start-to-start interval on one provider clock.<br>`httpmock.spacingMinimum` | `the HTTP mock "customer-recovers" attempt 2 should start at least "50ms" after the previous attempt started`<br>[P10](../../acceptance/features/resilience.feature) |
| Limit the start-to-start interval on one provider clock.<br>`httpmock.spacingMaximum` | `the HTTP mock "customer-recovers" attempt 2 should start at most "2s" after the previous attempt started`<br>[P10](../../acceptance/features/resilience.feature) |

Related · [Measure provider service time](#service-time) · [Inspect a particular retry](#attempts)

<!-- /steps -->

<a id="transport"></a>
### Check a client transport failure

Use an explicit attempt to inspect a timeout, an interrupted body or cancellation. Check the last client attempt and its phase independently of any fault recorded by a mock. [Guide](http-resilience.md#attempts)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Attempt a bodyless request within the shorter of the supplied and configured timeouts.<br>`httpclient.attempt` | `I attempt an HTTP request to "GET /test/receipt/stall-body" with timeout "500ms"`<br>[P46](../../acceptance/features/transport.feature) |
| Cancel a bodyless request when the selected number of response bytes arrives before EOF.<br>`httpclient.cancel` | `I attempt an HTTP request to "GET /test/receipt/stall-prefix" and cancel after 2 body bytes`<br>[P47](../../acceptance/features/transport.feature) |
| Check the transport failure and phase of the last explicit attempt.<br>`httpclient.failure` | `the HTTP attempt should fail with "incomplete body" during "body read"`<br>[P44](../../acceptance/features/transport.feature) |
| Check the inclusive elapsed time through failure or completion of the last explicit attempt.<br>`httpclient.attemptElapsed` | `the HTTP attempt should finish within "1500ms"`<br>[P44](../../acceptance/features/transport.feature) |

Related · [Inspect a particular retry](#attempts) · [Limit the total response time](#total)

<!-- /steps -->

<a id="specialized"></a>
## Specialized HTTP

- [Read live SSE and NDJSON records](#streams)
- [Verify a binary download](#downloads)
- [Submit a form and inspect its parts](#forms)
- [Inspect repeated headers and cookies](#metadata)
- [Check a response against OpenAPI](#contract)
- [Check all pages of a result](#pages)
- [Wait for an asynchronous report](#reports)
- [Compare concurrent requests](#concurrent)

<a id="streams"></a>
### Read live SSE and NDJSON records

Opening a named stream clears the active ordinary response. Read the next SSE event or NDJSON record, then inspect it repeatedly. The combined SSE check `should deliver event` advances once. Confirm the end before checking trailers, or cancel early. [Guide](http-streams.md#current)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Open one GET stream using a name and value table of format and limits.<br>`httpclient.openStream` | `I open HTTP stream "progress" to "GET /test/progress/${customerId}"`<br>[P49 · Table](../../acceptance/features/streams.feature) |
| Compare one response header before reading the stream.<br>`httpclient.streamHeader` | `HTTP stream "progress" header "Content-Type" should equal "text/event-stream"`<br>[P49](../../acceptance/features/streams.feature) |
| Read one complete SSE event and make it current on this stream.<br>`httpclient.nextEvent` | `I read the next SSE event from HTTP stream "progress"`<br>[P49](../../acceptance/features/streams.feature) |
| Check the current SSE event type without reading another event.<br>`httpclient.eventType` | `HTTP stream "progress" event type should equal "payment"`<br>[P49](../../acceptance/features/streams.feature) |
| Check the current SSE event ID without reading another event.<br>`httpclient.eventID` | `HTTP stream "progress" event ID should equal "${customerId}-1"`<br>[P49](../../acceptance/features/streams.feature) |
| Read one complete SSE event and compare its type and ID.<br>`httpclient.streamEvent` | `HTTP stream "progress" should deliver event "payment" with ID "${customerId}-1"`<br>[P50](../../acceptance/features/streams.feature) |
| Read one complete JSON document from a line-delimited stream.<br>`httpclient.streamRecord` | `I read the next NDJSON record from HTTP stream "export"`<br>[P51](../../acceptance/features/streams.feature) |
| Check one JSONPath result in the current NDJSON record or SSE data.<br>`httpclient.streamField` | `HTTP stream "progress" field "$.status" should equal "PENDING"`<br>[P49](../../acceptance/features/streams.feature) |
| Check the exact record count, require EOF and collect trailers.<br>`httpclient.streamEnd` | `HTTP stream "progress" should end after 3 records`<br>[P49](../../acceptance/features/streams.feature) |
| Compare one trailer after a stream reaches EOF.<br>`httpclient.streamTrailer` | `HTTP stream "export" trailer "X-Record-Count" should equal "3"`<br>[P51](../../acceptance/features/streams.feature) |
| Cancel the request and close the active response body.<br>`httpclient.cancelStream` | `I cancel HTTP stream "progress"`<br>[P50](../../acceptance/features/streams.feature) |

<details>
<summary>httpclient.openStream · Table</summary>

```gherkin
When I open HTTP stream "progress" to "GET /test/progress/${customerId}"
  | name | value |
  | format | sse |
  | total | 5s |
  | first | 2s |
  | idle | 3s |
  | bytes | 2048 |
  | recordBytes | 256 |
  | records | 3 |
```

</details>

Related · [Revisit a named response](#history) · [Verify a binary download](#downloads)

<!-- /steps -->

<a id="downloads"></a>
### Verify a binary download

A download clears the ordinary response. Save a header from the last completed download and compare its digest against the matching encoded or decoded bytes. An unavailable encoded size cannot be treated as zero. [Guide](http-captures.md#headers)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Read a GET response incrementally and limit the decoded bytes.<br>`httpclient.download` | `I download "GET /test/binary/receipt" within 2097152 decoded bytes`<br>[P58](../../acceptance/features/downloads.feature) |
| Read a GET response with separate limits for visible encoded and decoded bytes.<br>`httpclient.downloadBounded` | `I download "GET /test/binary/receipt" within 65536 encoded and 2097152 decoded bytes`<br>[P57](../../acceptance/features/downloads.feature) |
| Check the status of the latest completed download.<br>`httpclient.downloadStatus` | `the HTTP download status should be 200`<br>[P55](../../acceptance/features/downloads.feature) |
| Compare a single header of the latest completed download.<br>`httpclient.downloadHeader` | `the HTTP download header "Content-Type" should equal "application/octet-stream"`<br>[P55](../../acceptance/features/downloads.feature) |
| Save the only value of a header from the latest completed download in scenario state.<br>`httpclient.downloadSaveHeader` | `I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"`<br>[P55](../../acceptance/features/downloads.feature) |
| Compare the encoded or decoded size of the latest completed download.<br>`httpclient.downloadSize` | `the HTTP download "decoded" size should be 2097152 bytes`<br>[P55](../../acceptance/features/downloads.feature) |
| Compare the encoded or decoded SHA-256 digest with a hexadecimal string.<br>`httpclient.downloadDigest` | `the HTTP download "decoded" SHA-256 should equal "91d3beb88a9b2f778a6c44a1c53b63d3c79931845a9aef84b3fb414610bd1938"`<br>[P55](../../acceptance/features/downloads.feature) |
| Require a transport-decoded response without encoded size or digest.<br>`httpclient.downloadUnavailable` | `the HTTP download encoded measurements should be unavailable`<br>[P58](../../acceptance/features/downloads.feature) |

Related · [Measure the response body](#response-size) · [Revisit a named response](#history)

<!-- /steps -->

<a id="forms"></a>
### Submit a form and inspect its parts

Use a table to keep repeated fields in order. Check the parts recorded on a specific mock attempt against an independent fixture. [Guide](http-forms.md#overview)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Encode a name and value table with repeated keys.<br>`httpclient.form` | `I send a URL-encoded form to "POST ${env.BANK_URL}/form/${customerId}"`<br>[P62 · Table](../../acceptance/features/forms.feature) |
| Stream ordered parts from a name, type, value, file table. Use a literal fixture path for a file.<br>`httpclient.multipart` | `I send a multipart form to "POST /payments/${paymentId}/attachments"`<br>[P60 · Table](../../acceptance/features/forms.feature) |
| Check ordered part metadata and digests from the captured request bytes.<br>`httpmock.attemptParts` | `the HTTP mock "attachments" attempt 1 multipart parts should match "requests/parts.json"`<br>[P61](../../acceptance/features/forms.feature) |

<details>
<summary>httpclient.form · Table</summary>

```gherkin
When I send a URL-encoded form to "POST ${env.BANK_URL}/form/${customerId}"
  | name | value |
  | tag | café + 10% |
  | tag | a&b=c |
```

</details>

<details>
<summary>httpclient.multipart · Table</summary>

```gherkin
And I send a multipart form to "POST /payments/${paymentId}/attachments"
  | name | type | value | file |
  | note | text/plain | first |  |
  | note | text/plain | café |  |
  | file | application/octet-stream |  | uploads/sample.bin |
  | file | application/octet-stream |  | uploads/empty.bin |
```

</details>

Related · [Send a request](#send) · [Inspect a particular retry](#attempts)

<!-- /steps -->

<a id="metadata"></a>
### Inspect repeated headers and cookies

Count values before selecting a header value by position, starting at one. Cookie checks inspect the selected response. Set cookies explicitly for the next request. [Guide](http-semantics.md#headers)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Count header values as received, including empty values. Zero requires absence.<br>`httpclient.headerCount` | `the HTTP response header "ETag" value count should be 1`<br>[P63](../../acceptance/features/semantics.feature) |
| Check one value of a response header by its one-based index.<br>`httpclient.headerAt` | `the HTTP response header "Vary" value 1 should equal "Accept"`<br>[P63](../../acceptance/features/semantics.feature) |
| Require exactly one value and compare it with a previous value or literal.<br>`httpclient.headerDifferent` | `the HTTP response header "ETag" should differ from "${validator}"`<br>[P63](../../acceptance/features/semantics.feature) |
| Compare a single response cookie value.<br>`httpclient.cookie` | `the HTTP response cookie "locale" should equal "pt-BR"`<br>[P21](../../acceptance/features/transport.feature) |
| Compare a Set-Cookie attribute on the only cookie with the given name.<br>`httpclient.cookieAttribute` | `the HTTP response cookie "locale" attribute "Secure" should equal "true"`<br>[P21](../../acceptance/features/transport.feature) |

Related · [Check the selected response](#result) · [Reuse an ID or header](#values)

<!-- /steps -->

<a id="contract"></a>
### Check a response against OpenAPI

Check the selected JSON response against a local operation. Add separate assertions for the business values the schema allows to vary. [Guide](http-semantics.md#contract)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Check a selected buffered JSON response against an operation in a local OpenAPI 3.1.0 document.<br>`httpclient.contract` | `the HTTP response should match operation "getPayment" in "contracts/payments.json"`<br>[P65](../../acceptance/features/semantics.feature) |

Related · [Check the selected response](#result) · [Inspect repeated headers and cookies](#metadata)

<!-- /steps -->

<a id="pages"></a>
### Check all pages of a result

Check the complete ordered collection within a deadline. Page reads preserve the previously selected response, so a later status check still refers to that response. [Guide](http-pages.md#overview)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Compare ordered IDs across bounded GET pages with a local pagination fixture.<br>`httpclient.pages` | `I check HTTP pages from "list-payments" against "pages/multiple.json" within "3s"`<br>[P70](../../acceptance/features/pages.feature) |

Related · [Revisit a named response](#history) · [Wait for an asynchronous report](#reports)

<!-- /steps -->

<a id="reports"></a>
### Wait for an asynchronous report

Submit once. Poll the Location of the selected 202 response. A successful poll selects the terminal GET. Name the original submission first if you need it again. [Guide](http-reports.md#overview)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Read a same-origin 202 status resource by GET until the selected JSON field reaches its expected terminal value.<br>`httpclient.poll` | `I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"`<br>[P71](../../acceptance/features/reports.feature) |

Related · [Revisit a named response](#history) · [Check all pages of a result](#pages)

<!-- /steps -->

<a id="concurrent"></a>
### Compare concurrent requests

After the group, the last declared request is selected regardless of completion order. The status list counts duplicates in any order. Selection by status requires exactly one matching response. [Guide](http-concurrency.md#overview)

<!-- steps -->

| Purpose and ID | Example and scenario |
|---|---|
| Send two to eight named requests from one JSON or YAML list and wait for every worker.<br>`httpclient.concurrent` | `I send concurrent HTTP requests`<br>[P74 · Doc String (yaml)](../../acceptance/features/concurrency.feature) |
| Check every status in the latest group, including duplicates, in any order.<br>`httpclient.concurrentStatuses` | `the concurrent HTTP responses should have statuses "200,412"`<br>[P77](../../acceptance/features/concurrency.feature) |
| Select the only response in the latest group with this status.<br>`httpclient.concurrentSelect` | `I select the concurrent HTTP response with status 200`<br>[P76](../../acceptance/features/concurrency.feature) |

<details>
<summary>httpclient.concurrent · Doc String (yaml)</summary>

```gherkin
When I send concurrent HTTP requests
  """yaml
  - name: first
    target: create-payment
    file: requests/payment.json
    headers: {Idempotency-Key: "${key}"}
    timeout: 4s
  - name: second
    target: create-payment
    file: requests/payment.json
    headers: {Idempotency-Key: "${key}"}
    timeout: 4s
  """
```

</details>

Related · [Revisit a named response](#history) · [Check the selected response](#result)

<!-- /steps -->
