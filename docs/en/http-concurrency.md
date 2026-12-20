<a id="overview"></a>
# Exercise overlapping HTTP requests

Keep Godog scenarios sequential. Within one step, send a bounded group of
requests and wait for all workers. Use the ordinary [HTTP client](http-client.md)
and [payment setup](payments.md#run). In [P74](../../acceptance/features/concurrency.feature)
the Background generates a customer ID and enables the customer and bank mocks.

```gherkin
Given I generate a UUID as "key"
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
Then the concurrent HTTP responses should have statuses "201,201"
When I select the HTTP response for "first"
And I save the HTTP response field "$.id" as "paymentId"
Then the HTTP response field "$.status" should equal "AUTHORIZED"
When I select the HTTP response for "second"
Then the HTTP response field "$.id" should equal "${paymentId}"
And the HTTP response field "$.status" should equal "AUTHORIZED"
And the HTTP mock "get-customer" should have been called once
And the HTTP mock "authorize-payment" should have been called once
```

Generate a shared key before the group. A separate `${uuid()}` in each
header would produce two distinct values and allow two charges.

<a id="members"></a>
## Prepare each request

Use a JSON or YAML Doc String with two to eight entries. The client resolves
each input in declaration order on the scenario thread. An invalid entry
prevents the whole group from sending. Clear any pending single-request options
by completing that send before the group.

| Key | Meaning |
| --- | --- |
| `name` | Required literal HTTP token of up to 64 characters, unique across named requests in this scenario |
| `target` | Required endpoint name or method and URL, with the usual origin and path rules |
| `headers` | Optional object of string values. Each request has its own overrides of same-origin defaults |
| `file` | Literal relative path to a [body fixture](resources.md#formats) |
| `json` | Inline JSON value, including structured values supplied through placeholders |
| `timeout` | Optional positive duration up to 30s. Each member uses the shortest of this limit, 30s, its configured HTTP timeout and the caller deadline |

Omit both body fields for an empty request. At most one body field is allowed.
Each encoded request and buffered response is limited to 1 MiB. Each request
uses a fresh HTTP/1.x connection without redirects or automatic retries.
All client round trips enter a barrier before network I/O starts. The
server still controls scheduling. A [loopback test](../../httpclient/concurrency_test.go)
requires both handlers to start before either can respond.

Workers own separate inputs and results. A transport error, timeout or
caller cancellation stops the group, joins the workers and publishes no
partial responses. Requests that have reached the service can still take effect.
Use idempotency keys for operations that support safe replay.

<a id="winner"></a>
## Check the result independently of completion order

HTTP errors such as 409 and 412 are completed responses. Successful groups
append results to history in declaration order and select the last listed
request. Select any response by name. The status list checks the latest
group in any order and counts duplicates. Selection by status requires
exactly one match in that group.

P75 checks a conflicting amount under the same key. P76 requires one
successful refund and one rejection. P77 creates a payment, saves its ID,
then reads its current validator and races two distinct updates.

```gherkin
When I send an HTTP request to "get-payment"
And I save the HTTP response header "ETag" as "validator"
When I send concurrent HTTP requests
  """yaml
  - name: north
    target: update-payment
    headers: {If-Match: "${validator}"}
    json: {description: North}
  - name: south
    target: update-payment
    headers: {If-Match: "${validator}"}
    json: {description: South}
  """
Then the concurrent HTTP responses should have statuses "200,412"
When I select the concurrent HTTP response with status 412
Then the HTTP response field "$.code" should equal "PRECONDITION_FAILED"
When I select the concurrent HTTP response with status 200
And I save the HTTP response field "$.description" as "winningDescription"
And I send an HTTP request to "get-payment"
Then the HTTP response field "$.description" should equal "${winningDescription}"
```

[Independent checks](../../acceptance/concurrency_test.go) read stored payments
and count dependency calls. The [payment runner](../../scripts/run_payment.py)
also [blocks one bank call](../../acceptance/testdata/causal/concurrent_test.go),
cancels a waiting duplicate and verifies that an unrelated key completes
before release. The original result remains available for replay.
See the [portable cases](../../spec/http-concurrency.json) for group limits,
ambiguous results and failure before dispatch.
