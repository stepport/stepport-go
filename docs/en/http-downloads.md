<a id="overview"></a>
# Verify a binary download

A download reads one GET response incrementally, including an HTTP error
response. It retains the status, headers, byte counts and SHA-256 digests.
It never saves the payload or opens a file. Compare with a known digest
computed independently using the same representation.

The [receipt scenarios](../../acceptance/features/downloads.feature) use a
2 MiB sequence of bytes from 0 to 255 repeated 8,192 times. P57 requests
gzip explicitly to see both representations. The encoded count and digest
depend on the compressor in the pinned Playground image. The independent
client measures a separate raw response and checks both values against
the download steps, including a limit one byte too small.

```gherkin
Given I set the HTTP request headers
  | name            | value |
  | Accept-Encoding | gzip  |
When I download "GET /test/binary/receipt" within 65536 encoded and 2097152 decoded bytes
Then the HTTP download status should be 200
And the HTTP download header "Content-Encoding" should equal "gzip"
And I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"
And the HTTP download "decoded" SHA-256 should equal "${receiptDigest}"
And the HTTP download "decoded" size should be 2097152 bytes
And the HTTP download "decoded" SHA-256 should equal "91d3beb88a9b2f778a6c44a1c53b63d3c79931845a9aef84b3fb414610bd1938"
```

The first digest check compares the decoded bytes with the server's claim.
The second checks an independently computed constant. A server returning
the wrong file with a matching header would pass the first check alone.
The gzip bytes have their own `encoded` digest.

Use a GET endpoint or a direct target and the usual [request options](http-client.md#options).
The download consumes those options, rejects a pending request name and
uses a fresh HTTP/1.1 connection with the configured timeout. It follows no redirects.
It clears the active buffered response and attempt. A named response remains
selectable. Download checks refer to the most recent download in this scenario.
Each new download clears the previous measurements, even on failure.
Downloads have no entry in `httpclient.History`. Ordinary sends keep their
1 MiB response limit and [body size semantics](http-measurements.md#client).

<a id="limits"></a>
## Choose which bytes to limit

- `encoded` covers the HTTP body before content decoding. Headers, chunk
  framing and TLS overhead are excluded. `decoded` covers the resulting
  body. Identity responses have equal measurements. A single gzip coding
  is also supported. Unknown or stacked codings fail.
- Limits are inclusive, from 0 through 67,108,864 bytes. The reader can
  consume one extra byte at each limit to detect overflow. It counts actual
  bytes and checks gzip integrity through EOF. Overflow, an interrupted
  read, cancellation or a corrupt member closes the body and leaves no
  partial result. Failure messages omit the payload.
- SHA-256 expectations take 64 hexadecimal digits, in either case, after
  interpolation. [Capture a header](http-captures.md#headers) as text only
  when exactly one value is present. Capturing does not send a request,
  retain a payload or change the selected buffered response.

P58 leaves negotiation to the Go transport. If it decompresses the body,
it removes the encoding metadata. Encoded size and digest are unavailable.
An encoded limit or comparison then fails explicitly.

```gherkin
When I download "GET /test/binary/receipt" within 2097152 decoded bytes
Then the HTTP download status should be 200
And the HTTP download encoded measurements should be unavailable
And the HTTP download "decoded" size should be 2097152 bytes
```

The decoded-only action still caps any **visible** encoded body at 64 MiB.
For a mandatory encoded ceiling, set `Accept-Encoding` explicitly to
`identity` or `gzip` and supply both limits. See the
[portable cases](../../spec/http-downloads.json) for zero bytes, non-UTF-8
data, invalid encodings and overflow.

<a id="ranges"></a>
## Resume and verify a receipt

P56 uses two disjoint ranges. The pinned service sends identity bytes
for a range, even when gzip was requested. Verify each response status,
`Content-Range` and digest separately. In both replies `X-Receipt-SHA256`
identifies the full decoded receipt. Save it from the first 206 response
and compare it with the second header. Each part has its own body digest.

```gherkin
Given I set the HTTP request headers
  | name            | value           |
  | Accept-Encoding | gzip            |
  | Range           | bytes=0-1048574 |
When I download "GET /test/binary/receipt" within 1048575 encoded and 1048575 decoded bytes
Then the HTTP download status should be 206
And the HTTP download header "Content-Range" should equal "bytes 0-1048574/2097152"
And I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"
And the HTTP download "decoded" SHA-256 should equal "d8222d77ac43a9391cb348ce3a3bb3c0221a4a666e907b5bc77de56a41f37848"
Given I set the HTTP request headers
  | name  | value          |
  | Range | bytes=1048575- |
When I download "GET /test/binary/receipt" within 1048577 decoded bytes
Then the HTTP download status should be 206
And the HTTP download header "Content-Range" should equal "bytes 1048575-2097151/2097152"
And the HTTP download header "X-Receipt-SHA256" should equal "${receiptDigest}"
And the HTTP download "decoded" SHA-256 should equal "cf478bc4aee081811ebd7e762a01c8c17331e70ebed5215bbfe482d5cb0d0612"
```

A range starting at byte 2,097,152 returns 416 with an empty body.
The [independent client](../../acceptance/downloads_test.go) hashes the
ranges in order and compares the result with a generated expectation.
It also verifies the decompressed receipt and rejects truncated gzip.
P59 uses [explicit cancellation](http-resilience.md#attempts) at 65,536
bytes before reading a fresh prefix.
