<a id="overview"></a>
# Test interrupted requests and safe payment replay

Use the [payment runner](payments.md#run) with the pinned Playground.
For the [interrupted receipt profiles](https://github.com/stepport/stepport-playground/blob/32356f1fb97abb5fa043a48d43616f5cdcfe7830/docs/en/index.md#interruptions),
connect directly over HTTP/1.1. A proxy can buffer the body or turn a
disconnect into a complete HTTP error response.

<a id="attempts"></a>
## Assert an expected transport failure

Normal sends still stop at a transport error. An explicit attempt lets
the scenario check a supported failure and continue. In [P44](../../acceptance/features/transport.feature),
the server declares four bytes but sends only `PA`. A new request then
succeeds on the same service.

```gherkin
When I attempt an HTTP request to "GET /test/receipt/truncated" with timeout "500ms"
Then the HTTP attempt should fail with "incomplete body" during "body read"
And the HTTP attempt should finish within "1500ms"
When I send an HTTP request to "GET /test/receipt/fixed"
Then the HTTP response status should be 200
And the HTTP response body should be 4 bytes
```

An attempt takes a bodyless endpoint or a direct target. Its timeout must
be positive and can shorten the [configured deadline](http-client.md#options).
The last check on elapsed time is inclusive. It measures from dispatch
through completion or failure using a monotonic clock.

| Case | Profile | Expected failure | Phase |
|---|---|---|---|
| P44 | `truncated` | `incomplete body` | `body read` |
| P45 | `stall-headers` | `timeout` | `before headers` |
| P46 | `stall-body` | `timeout` | `body read` |
| P47 | `stall-prefix` | `cancelled` | `body read` |
| P48 | `disconnect` | `connection lost` | `before headers` |

P47 cancels only the request after reading a controlled prefix. The
configured timeout bounds the wait. Choose a threshold of 1 to 1,048,576
body bytes. Use a fixture that withholds a known suffix. A read that
already reports EOF cannot demonstrate cancellation.

```gherkin
When I attempt an HTTP request to "GET /test/receipt/stall-prefix" and cancel after 2 body bytes
Then the HTTP attempt should fail with "cancelled" during "body read"
And the HTTP attempt should finish within "1500ms"
```

- A complete response remains selectable. A 4xx or 5xx bypasses the
  byte-triggered cancellation and a complete error response fails the
  transport failure check. A missing file, invalid configuration or
  unsupported transport error still stops the step.
- Attempts use a fresh connection with the standard Go transport to
  prevent automatic retries on a broken reused connection. They retain
  only the failure type, phase and elapsed time on failure. They never
  select or save a partial response. A new send or successful selection
  clears the attempt. Check the outcome before moving on.
- The CLI returns 0 for satisfied checks. An incorrect expectation
  returns 1, skips later steps and records a redacted failure in
  [JUnit XML](run.md#junit). See the [portable cases](../../spec/http-resilience.json).

<a id="replay"></a>
## Check when a key may be used again

The default guarantee lasts for the lifetime of **one Playground instance**.
A restart clears the in-memory keys. Reuse the same key and payment data.

| Scenario | What must happen |
|---|---|
| [P36](../../acceptance/features/idempotency.feature) | A replay after deletion returns the original ID and Location. A GET still returns 404. |
| [P37](../../acceptance/features/resilience.feature) | Two customer 503s release the key before any bank call. The next submission succeeds with one authorisation. |
| P38 | A refund on a declined payment returns 409 `NOT_AUTHORIZED`. A fresh read still shows `DECLINED`. |
| [P39](../../acceptance/features/notifications.feature) | A bank timeout and its replay both return 504 `BANK_TIMEOUT`. There is one bank attempt, no payment and no notification. |

A bank may have acted before its reply was lost. P32 and P40 check
`emptyResponse` and `connectionReset`. P41 records 429 and `Retry-After`.
Each produces 502 `INVALID_BANK_RESPONSE` with one bank attempt. The
customer retry in P10 applies to a 503 on a lookup. It does not apply to
the bank POST. Independent checks inspect the journals and payment store.

<a id="dribble"></a>
## Delay parts of a mock response

P42 uses this [bank reply](../../acceptance/notifications.yaml). The
500 ms deadline expires before the full decision arrives. P39 and P42
check two seconds of silence on the isolated notification stack.

```yaml
response:
  status: 200
  json: {decision: AUTHORIZED}
  dribble: {chunks: 6, duration: 1200ms}
```

Set `dribble` on a reply with a body. Choose 2–64 chunks, with at least
one encoded body byte per chunk, and a total duration of at most 30 seconds
in whole milliseconds, at least one per chunk. Fixed `delay`, `fault`,
HEAD and bodyless statuses are incompatible. WireMock schedules the
writes and may wait before the first part. TCP can combine writes.

[P43](../../acceptance/features/mocks.feature) removes `Accept-Encoding`
so compression does not hide the first part. Use [client measurements](http-measurements.md#client)
to verify delivery. WireMock 3.13.2-3 can record zero service time while
writes are pending. StepPort retains request evidence but rejects service
timing, reply checks and time-based ordering for dribbled replies.

The runner also injects [two loopback bank tests](../../acceptance/testdata/causal/bank_body_test.go)
into the pinned service via a temporary Go overlay. Both deliver a valid
JSON decision with a missing final byte declared by Content-Length.
A short read yields 502 and a stall yields 504. Neither case creates a
payment, retries authorisation on replay or triggers a notification.
See [64 KiB boundaries](http-boundaries.md) for complete but oversized bodies.
