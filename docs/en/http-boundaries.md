<a id="overview"></a>
# Check the 64 KiB payment limits

The Playground accepts payment requests and bank responses up to 65,536
bytes, including the last byte. These limits are independent of StepPort's
[1 MiB response and 4 MiB journal limits](http-measurements.md).
A rejection here is an HTTP response from the application.

Run the [payment suite](payments.md#run) to build the pinned Playground
and exercise all nine cases in [TestHTTPBodyLimits](../../acceptance/http_boundaries_test.go).
For a dedicated base stack with the environment from that guide, run just
the boundary tests from the repository root.

```sh
go test -count=1 -race -v -tags=acceptance -run '^TestHTTPBodyLimits$' ./acceptance
```

| Body varied | 65,535 and 65,536 bytes | 65,537 bytes |
|---|---|---|
| JSON sent to `POST /payments` | 201, one authorised payment | 400 `INVALID_REQUEST`, no customer or bank calls |
| Bank JSON returned to the Playground | 201, one authorised payment | 502 `INVALID_BANK_RESPONSE`, one authorisation attempt |
| XML sent to `POST /test/xml` without `Content-Length` | 200, identical bytes | 400 `INVALID_REQUEST` |

<a id="evidence"></a>
## Keep the bytes intact

Vary one body at a time. Append ASCII spaces after the complete document
to reach each size. Even the first 65,536 bytes of the largest body form
a valid document, so a server that silently truncates it would accept it
and fail the test. Count UTF-8 bytes, including both bytes of `é` in
`<receipt>café</receipt>`.

For JSON requests, use the [text Doc String](resources.md#formats) and set
`Content-Type` to `application/json`. Use [bodyText](http-mock.md#routing)
for the bank reply. Passing prepared strings through scenario values
preserves the spaces that a JSON encoder could remove. A loopback receiver
compares each request with the original bytes before forwarding it. The
XML control uses chunked HTTP/1.1 to exercise a missing declared length.

The tests read both WireMock journals before cleanup and compare the
recorded bank body with the generated reply. Independent payment queries
require exactly one payment after success and none after rejection.
Use a dedicated stack. Each run leaves successful payments on the instance
until you restart it.
