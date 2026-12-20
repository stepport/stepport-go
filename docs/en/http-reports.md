<a id="overview"></a>
# Poll a status resource

Submit once and poll the Location of the selected 202 response.
[Report scenarios P71–P73](../../acceptance/features/reports.feature)
cover completion, an expected failure and a report held until a separate
PUT releases it. A [negative control](../../acceptance/pages_test.go)
leaves a job pending throughout the wait and checks that the deadline
expires without changing its state.

```gherkin
Given I name the next HTTP request "submission"
When I send an HTTP request to "POST /reports"
Then the HTTP response status should be 202
And I save the HTTP response field "$.id" as "reportId"
And I save the HTTP response header "Location" as "statusURL"
And the HTTP response header "Location" should equal "/reports/${reportId}"
When I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
Then the HTTP response status for "submission" should be 202
And the HTTP response status should be 200
And the HTTP response field "$.id" should equal "${reportId}"
And the HTTP response field "$.status" should equal "COMPLETED"
When I select the HTTP response for "submission"
Then the HTTP response status should be 202
And the HTTP response field "$.status" should equal "PENDING"
And the HTTP response header "Location" should equal "${statusURL}"
```

The step resolves one Location against the effective request URL. It
accepts relative references and absolute HTTP(S) URLs of the same scheme
and exact host including port. It rejects network-path references, user
information, fragments, invalid URLs and cross-origin destinations. The
header is never evaluated as a template. The GET uses configured headers
on the configured origin and consumes options set for polling. It does
not inherit the submission's explicit headers, cookies or body. Query
overrides are rejected. Each read uses a fresh HTTP/1.x connection with
the standard transport. No redirects or implicit retries are followed.

<a id="wait"></a>
## Decide when to stop

- The first GET runs immediately unless Retry-After delays it. A 200
  JSON response must have a single string at the given JSONPath. Recheck
  the pending value. Accept the expected terminal value even on the
  first read. Any other value fails immediately.
- Only the pending value and HTTP 429 or 503 trigger another GET. Other
  statuses, transport errors and malformed responses fail. After each
  retryable result wait at least the configured [observation interval](assertions.md#wait),
  normally 50 ms. A single Retry-After on the 202 or a retryable response
  sets the earliest next read. Use nonnegative decimal seconds up to
  4,294,967,295 or an HTTP date. Invalid or repeated values fail.
- The total wait, including delays, is positive and at most one minute.
  Stop after at most 100 reads. Each GET respects caller cancellation,
  the client timeout and the normal 1 MiB body limit. The step records
  only the successful terminal GET in [history](http-client.md#response).
  A pending request name applies to that result. A named submission
  remains available after polling.

See the [portable examples](../../spec/http-pages.json) and
[loopback counters](../../httpclient/pages_test.go) for failed reads,
cancellation and attempts to redirect credentials.
