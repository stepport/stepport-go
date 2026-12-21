<a id="overview"></a>
# Measure HTTP bodies and delivery times

A receipt can send headers immediately and then pause before the first
byte of its body. A retry can start late because the previous lookup took
time to serve. Choose the observation point that answers your question.
[Run the payment suite](payments.md#run) against the pinned
[receipt profiles](https://github.com/stepport/stepport-playground/blob/f4162a63dbe4e9d558e0e04ba7620a7f850e1cdd/docs/en/index.md#receipt).
All limits below are inclusive. Failed checks report the expected bound
and the measurement when available.

<a id="client"></a>
## Inspect the selected response

[P33](../../acceptance/features/transport.feature) checks both limits on
the four bytes of `PAID`. P20 checks zero bytes after deletion.

```gherkin
Then the HTTP response body should be at least 4 bytes
And the HTTP response body should be at most 4 bytes
```

Select the saved response for `accented` to check `café`. It has four
characters and five bytes in UTF-8. Selection does not resend the request.

```gherkin
Then the HTTP response body should be 5 bytes
```

Count bytes read from the final response body, excluding headers and
transfer framing. A declared `Content-Length` can be absent or describe
compressed content. Go normally decodes gzip when it adds the negotiation
header itself. Explicitly requesting gzip leaves encoded bytes for the
client to read. Neither measurement gives total network traffic. The
1 MiB limit applies to the bytes read. A read error or excess data fails
the send without saving a partial result.

All times use the client's monotonic clock. Start just before sending,
after preparing the request. The first four timestamps below include
any time spent obtaining a connection.

| Measurement | End point |
|---|---|
| `first response byte` | First transport signal, possibly for a 1xx or redirect. Unavailable without the signal. |
| `headers` | The HTTP client returns the final response headers, including time spent following redirects. |
| `first body byte` | First read returning data from the final body. Unavailable for an empty body. |
| `completion` | Successful read through the end of the body, as in the existing total time step. |
| `body read` | Duration from final headers to completion, including the wait for body data. |

Use a literal nonnegative Go duration. Zero is a valid measurement.
Missing samples never become zero. The selected response retains the
measurements, while [Go history](http-client.md#response) still exposes
only the total duration.

P34 delays headers by 400 ms. Once the headers arrive the body is ready.

```gherkin
Then the HTTP response time for "first response byte" should be at least "300ms"
And the HTTP response time for "headers" should be at least "300ms"
And the HTTP response time for "body read" should be at most "250ms"
```

For `late-body`, P34 selects a response whose headers were flushed before
the 400 ms pause.

```gherkin
Then the HTTP response time for "headers" should be at most "250ms"
And the HTTP response time for "first body byte" should be at least "300ms"
And the HTTP response time for "body read" should be at least "300ms"
```

P35 receives `PA` and then `ID` without a declared length. It expects
the first body byte within 250 ms and completion between 300 ms and 2 s.
These are budgets for a local test stack. Scheduling, proxy buffering
and decompression can affect when a read returns. The send still reads
the entire bounded body before the next step runs.

P12 requires a 504 with `BANK_TIMEOUT` within 1.5 s. This gives the
500 ms bank deadline room for a customer lookup but rejects a 504 that
waits for the entire 2 s mock delay.

<a id="provider"></a>
## Inspect a recorded attempt

Use the [one-based attempt order](http-observations.md#order) of one
active mock. [P29](../../acceptance/features/mocks.feature) checks the
67 bytes of a probe. P20 limits the bank authorisation to 84 bytes.

```gherkin
Then the HTTP mock "probe" attempt 1 request body should be 67 bytes
And the HTTP mock "probe" attempt 1 request body should be at least 67 bytes
And the HTTP mock "probe" attempt 1 request body should be at most 67 bytes
```

WireMock must retain the original request capture in `bodyAsBase64`.
An explicit empty capture counts as zero. Missing or invalid data
cannot be replaced by a header, text field or re-encoded JSON. WireMock
can decode gzip before recording a request. For example, a 25-byte
encoded request may leave five captured bytes. Keep complete journals
without trimming or eviction. Each snapshot is limited to 4 MiB.
Byte bounds are unsigned decimal integers through 9223372036854775807.

[P10](../../acceptance/features/resilience.feature) delays the first
customer reply by 100 ms. A 503 triggers one retry. A 200 allows
authorisation. The test leaves the application's retry policy unchanged.

```gherkin
Then the HTTP mock "customer-recovers" attempt 1 service time should be at least "50ms"
And the HTTP mock "customer-recovers" attempt 1 service time should be at most "2s"
And the HTTP mock "customer-recovers" attempt 2 should start at least "50ms" after the previous attempt started
And the HTTP mock "customer-recovers" attempt 2 should start at most "2s" after the previous attempt started
```

WireMock records arrival in `request.loggedDate` and service duration
in `timing.totalTime`. The end of the provider interval is their sum.
Use nonnegative whole milliseconds, for example `50ms` or `2s`.
The spacing between starts is the difference between consecutive
arrival timestamps. With a service time of 123 ms and starts 159 ms apart,
the gap after the first reply is only 36 ms. A configured delay cannot
supply either measurement.

Timing requires completed provider records with a status and no fault.
Spacing requires two distinct increasing starts. Overlapping intervals
need an independent order from the complete mapping sequence. Missing
times, tied starts and comparisons across provider clocks cannot establish
spacing. Even a completed record can outlive a disconnected client.
Only the caller can confirm consumption.

See the [portable cases](../../spec/http-measurements.json) for boundaries,
unavailable evidence and negative controls.
