<a id="overview"></a>
# Read HTTP streams one record at a time

Use [the HTTP client](http-client.md) to read a record before a payment
finishes. In [P49 and P51](../../acceptance/features/streams.feature), the server
withholds the next record until a separate request releases it. A client
that buffers the entire response will time out before it can send that request.
Run the scenarios with the [payment suite](payments.md#run).

<a id="limits"></a>
## Open, bound and close a stream

Opening consumes the pending headers, cookies and query parameters. Use a
GET endpoint or direct GET target. StepPort uses a fresh HTTP/1.x connection
with the standard Go transport and disables redirects and automatic retries.
The response must have status 200 and the media type for the selected format.
The stream has its own scenario-local name. Use at most 32 distinct names
and never reuse one, even after cancellation. Reserve request names for
buffered sends. Opening clears the selected response and attempt while
preserving named responses and the exchange history.

Specify each option once in a `name`, `value` table. Durations and counts must
be positive. Byte and record limits may only be lowered.

| Option | Default | Meaning |
| --- | --- | --- |
| `format` | Required | `sse` for `text/event-stream` or `ndjson` for `application/x-ndjson` |
| `total` | 1 minute | Whole operation, also bounded by the configured HTTP timeout and caller context |
| `first` | 5 seconds | From opening through the first complete record or EOF |
| `idle` | 5 seconds | From one record read through the next record or EOF, including intervening steps |
| `bytes` | 8 MiB | Body bytes exposed by the transport, including delimiters and heartbeats |
| `recordBytes` | 64 KiB | One line of NDJSON or one SSE block, excluding line endings |
| `records` | 1000 | Maximum number of logical records |

Reads are demand-driven. The parser retains a 4 KiB read buffer, the
current record and SSE ID. It can inspect one extra byte to detect overflow.
A field check requires exactly one JSONPath result and compares it with
a literal or placeholder. Multiple checks on the same record do not advance
the stream. Mismatches identify the record and selector without printing data.
Keep secrets out of feature text and selectors.

Check the count with `should end after` to require EOF, close the body
and make trailers available. Use cancellation to stop early. Headers and
trailers require one matching value. Cancellation cannot prove completion.
StepPort also closes open streams during scenario cleanup after success or
failure. The caller context and deadlines interrupt blocked reads.

<a id="current"></a>
## Inspect the current event

Each named stream starts without a current record. The step
`I read the next SSE event` waits for a complete event and stores its type, ID
and JSON data together.
Check `event type`, `event ID` and individual `field` values in any order, as
often as needed. The type and ID checks compare exact strings after placeholder
expansion. Use the same `field` step for NDJSON. Only SSE has event metadata.

Reading another stream or sending a request leaves this record in place.
Checks never read more bytes, send a request, change the selected HTTP response
or reset the idle deadline. Reading the next event replaces this one.
Ending or cancelling the stream discards it.

The combined step in P50 still reads one event and checks both attributes.

```gherkin
Then HTTP stream "progress" should deliver event "payment" with ID "${customerId}-1"
```

To migrate, replace that line with these three steps from P49. Running both
forms for the same event would try to read twice.

```gherkin
When I read the next SSE event from HTTP stream "progress"
Then HTTP stream "progress" event type should equal "payment"
And HTTP stream "progress" event ID should equal "${customerId}-1"
```

<a id="sse"></a>
## Follow and resume payment events

P49 first enables the customer and bank mocks and prepares a payment by
sending the fixture in a POST to the scoped progress endpoint. Check the pending
event before releasing authorisation.

```gherkin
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
```

The SSE parser accepts UTF-8 split across reads, an initial BOM, LF, CRLF
or CR, and several events in a single read. A blank line dispatches an event
with data. The default type is `message`. The last ID persists until changed.
Assert the expected ID at each position to detect duplicates, gaps or reordered
events. The reader itself accepts repeated IDs. Consecutive data fields join
with LF and must form one JSON value. Comment heartbeats do not produce records
or extend deadlines. An incomplete final block is discarded. Asking for that
event fails with an unexpected end of stream. Transport interruptions still fail.

P50 disconnects after checking the first ID and subscribes once more with
that ID in `Last-Event-ID`. The service resumes at the next ID. A `retry` field cannot trigger a
reconnection. Both scenarios verify a single authorisation in the journal.
The [acceptance test](../../acceptance/streams_test.go) makes a separate GET
with the terminal ID and expects 204.

```gherkin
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
```

<a id="ndjson"></a>
## Verify export rows and trailers

P51 checks the first row while the rest of the export is blocked.

```gherkin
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
```

Empty lines are skipped. Each other line must contain one complete UTF-8
JSON value. LF and CRLF are accepted, as is a valid final record without
a newline. A bare CR, whitespace-only line, malformed JSON or truncated
record fails. P52 keeps the first export open while reading a filtered one.
It verifies that each stream still holds its own row and cancels only the
unfinished export. P53 uses a buffered response and
[an exact CSV fixture](../../acceptance/fixtures/responses/export.txt)
with LF endings. P54 checks zero records and a zero trailer. See the
[portable stream cases](../../spec/http-streams.json) and the
[interrupted export check](../../acceptance/streams_test.go).
