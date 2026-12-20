<a id="overview"></a>
# Upload and inspect forms

The [payment scenarios](../../acceptance/features/forms.feature) use the
usual [targets, request options and named responses](http-client.md).
Each form requires 1 to 32 data rows and at most 1 MiB after encoding,
including multipart framing. The encoder sets Content-Type and overrides
the configured default. Setting or removing it explicitly for the request
fails before sending. Keep confidential values out of feature text.

<a id="multipart"></a>
## Stream files from fixtures

P60 creates a payment and saves its ID. The server returns the size in
bytes and SHA-256 for each part, in order. The test also checks that a
missing file part is rejected and the original payment remains unchanged.

```gherkin
When I send a multipart form to "POST /payments/${paymentId}/attachments"
  | name | type                     | value | file               |
  | note | text/plain               | first |                    |
  | note | text/plain               | café  |                    |
  | file | application/octet-stream |       | uploads/sample.bin |
  | file | application/octet-stream |       | uploads/empty.bin  |
Then the HTTP response status should be 200
And the HTTP response body should match "responses/attachments.json"
```

Use the four columns in order. Supply a literal HTTP token for the field
name and a media type without parameters. Leave `file` blank to interpolate
the text in `value`, which may be empty. For a file, leave `value` blank
and use a literal relative path under the [fixture root](resources.md).
Its basename must be an HTTP token and becomes the transmitted filename.
Only regular files are opened. File bytes are never parsed or interpolated.
The encoder streams the parts with an unknown total length and closes
files on success, error or cancellation. It creates no temporary files
and cannot replay a file body on a 307 or 308 redirect.

The Playground accepts up to 12 parts, 64 KiB per part and 256 KiB for the
entire request. It requires at least one note and one file. See the
[receipt fixture](../../acceptance/fixtures/responses/attachments.json).

<a id="capture"></a>
## Inspect a captured request

P61 sends the same data directly to a separate bank mock. Check the
[recorded attempt](http-observations.md) with an ordered array of parts.

```gherkin
Then the HTTP mock "attachments" should have been called once
And the HTTP mock "attachments" attempt 1 multipart parts should match "requests/parts.json"
```

The [expected metadata](../../acceptance/fixtures/requests/parts.json)
includes the field name, optional filename, remaining headers as arrays,
byte count and SHA-256. The reader parses Content-Disposition and uses
the actual MIME boundary. It hashes raw bytes before any part decoding.
A missing or unreliable byte capture reports unavailable evidence. The
assertion never prints form data or opens files named by the peer.

<a id="url"></a>
## Encode repeated keys

P62 sends a separate form. Keys are sorted and repeated values preserve
row order. The encoded body is `tag=caf%C3%A9+%2B+10%25&tag=a%26b%3Dc`.

```gherkin
When I send a URL-encoded form to "POST ${env.BANK_URL}/form/${customerId}"
  | name | value      |
  | tag  | café + 10% |
  | tag  | a&b=c      |
Then the HTTP response status should be 204
And the HTTP mock "form" request should match "requests/form.yaml"
```

The [independent checks](../../acceptance/forms_test.go) decode the original
journal bytes. Compare with the [portable cases](../../spec/http-forms.json).
