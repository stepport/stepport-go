<a id="overview"></a>
# Check payment metadata and response contracts

Run [P63–P67](../../acceptance/features/semantics.feature) with the
[payment suite](payments.md#run). Each scenario creates a payment once.
Independent checks read its final state and count the customer and bank calls.

<a id="headers"></a>
## Inspect response fields and cookies

Header names are case-insensitive. Count values as exposed by Go's HTTP
client. An absent field has count zero. An empty field has count one.
A comma inside a value never splits it. Use a one-based index for repeated
values. Equality, capture and difference require exactly one value.
These checks use the selected buffered response. To capture an earlier
value, first [select its named exchange](http-client.md#response).
Capturing stores a string in the scenario. Only an explicit request
option forwards it. Keep credentials out of feature files.

P21 sets the request cookie `locale` to `pt-BR` and checks the reply.

```gherkin
When I send an HTTP request to "echo-cookie"
Then the HTTP response status should be 200
And the HTTP response cookie "locale" should equal "pt-BR"
And the HTTP response cookie "locale" attribute "Secure" should equal "true"
And the HTTP response cookie "locale" attribute "HttpOnly" should equal "true"
And the HTTP response cookie "locale" attribute "SameSite" should equal "Lax"
And the HTTP response cookie "locale" attribute "Path" should equal "/"
```

Cookie names are case-sensitive. Each Set-Cookie field is parsed separately.
An ambiguous name fails even for distinct paths. Attribute names ignore
case. Check `Secure` and `HttpOnly` as `true` or `false`, `SameSite` as
`Strict`, `Lax` or `None`, and `Path` and `Domain` as parsed strings.
Compare `Expires` in UTC using RFC 3339, for example `2027-06-09T10:18:14Z`.
Missing non-flag attributes fail. See the [metadata cases](../../spec/http-metadata.json).

<a id="cache"></a>
## Revalidate and edit a payment

Keep the validator exactly as received, including its quotes. The Playground
uses a strong ETag per representation and checks PATCH against the full JSON
representation. P63 starts with `paymentId` saved by the Background.

```gherkin
When I send an HTTP request to "get-payment"
Then the HTTP response status should be 200
And the HTTP response header "ETag" value count should be 1
And I save the HTTP response header "ETag" as "validator"
Given I set the HTTP request headers
  | name          | value        |
  | If-None-Match | ${validator} |
When I send an HTTP request to "get-payment"
Then the HTTP response status should be 304
And the HTTP response body should be empty
And the HTTP response header "ETag" should equal "${validator}"
And the HTTP response header "Cache-Control" should equal "private, no-cache"
And the HTTP response header "Vary" value 1 should equal "Accept"
Given I set the HTTP request headers
  | name     | value        |
  | If-Match | ${validator} |
When I send an HTTP request to "update-payment" with body
  """json
  {"description":"Order 714"}
  """
Then the HTTP response status should be 200
And the HTTP response should match operation "updatePayment" in "contracts/payments.json"
And the HTTP response header "ETag" should differ from "${validator}"
```

P63 retries the old validator with a different edit, expects 412 and
verifies the winning value with a fresh GET. P64 rejects malformed tags
and permits unconditional edits. For simultaneous attempts see
[concurrent requests](http-concurrency.md). P66 compares HEAD with GET
and checks OPTIONS. P67 checks both allowed and denied CORS preflights.

<a id="contract"></a>
## Check a local OpenAPI response

Opt in by adding the following assertion. It reads the
[local profile](../../acceptance/fixtures/contracts/payments.json) as
literal data under the [fixture root](resources.md#formats). It makes no
network requests. The offline CLI check verifies step grammar. The assertion
loads the contract at execution time. The payment runner checks that the
contract and [examples](../../acceptance/fixtures/contracts/examples.json)
match the pinned service.

```gherkin
When I send an HTTP request to "get-payment"
Then the HTTP response status should be 200
And the HTTP response should match operation "getPayment" in "contracts/payments.json"
```

- Use OpenAPI 3.1.0 in JSON or YAML. Supply a unique operationId. The
  effective method and full path must match the operation. A path parameter
  occupies one nonempty segment. Queries do not select operations.
- The exact numeric status and one Content-Type select a JSON response.
  Media keys use lowercase `application/json` or `application/*+json`
  with a concrete subtype. Parameters are ignored. No fallback to `default`
  or wildcards occurs. A declared header uses a string schema. If present
  it must be single-valued. Set `required: true` to require it.
- The supported JSON Schema 2020-12 subset requires `type`. It accepts
  object, array, string, integer, number, boolean and null. For nullable
  fields, use a pair such as `["string","null"]`. Objects support
  `properties`, `required` for declared properties and boolean
  `additionalProperties`. Arrays require `items`. Non-nullable strings
  can use an `enum`. A description is optional.
- A schema may consist of a single local `$ref` to
  `#/components/schemas/Name`. No remote or file references are resolved.
  Missing and cyclic references, unsupported schema keywords and invalid
  optional property schemas fail. Each selected response allows 4,096
  expanded schema nodes and 64 nested levels. Identifiers use at most
  128 ASCII letters, digits, underscores, dots or hyphens and start with
  a letter or underscore.
- A new optional property preserves existing responses. An unknown response
  property is allowed unless the schema sets `additionalProperties: false`.
  Diagnostics identify the operation and declared field path without
  printing values. See [portable cases](../../spec/http-contracts.json).

P65 checks full and summary JSON and the error responses for unsupported
Accept (406) and Content-Type (415). The assertion evaluates the selected
response only. Use ordinary steps to check request behaviour and bodyless
responses such as 304.
