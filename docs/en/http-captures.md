<a id="overview"></a>
# Save an HTTP value for a later step

Choose the source, select one value and give it a top-level scenario key
after `as`. Each row below uses a [payment scenario](payments.md#run).
Copy its setup before trying the excerpt.

| Source | Selection | Destination |
|---|---|---|
| [P16](../../acceptance/features/lifecycle.feature) · selected response | Body field `$.id` | `paymentId` |
| [P63](../../acceptance/features/semantics.feature) · selected response | Header `ETag` | `validator` |
| [P29](../../acceptance/features/mocks.feature) · only request to `probe` | Body field `$.amount` | `capturedAmount` |
| P29 · request matching `requests/bank-probe.yaml` | Header `X-Channel` | `capturedChannel` |
| P29 · request matching the same fixture | Body field `$.amount` | `selectedAmount` |
| [P55–P57](../../acceptance/features/downloads.feature) · latest completed download | Header `X-Receipt-SHA256` | `receiptDigest` |

A successful capture replaces the destination. On failure the original
value stays intact. Captures preserve the selected response and download.
They never resend the application request. Mock captures read the provider
journal. Use `stepport steps --id httpclient.downloadSaveHeader` to find the
[download example](http-downloads.md) in a CLI built from this revision.

<a id="fields"></a>
## Reuse a response field

P16 saves the ID in the Background after creating a payment. The
[endpoint configuration](../../acceptance/stepport.yaml) uses that ID in
the path of the next GET. The assertion reads the GET response.

```gherkin
And I save the HTTP response field "$.id" as "paymentId"
When I send an HTTP request to "get-payment"
Then the HTTP response status should be 200
And the HTTP response field "$.id" should equal "${paymentId}"
```

A whole placeholder preserves the JSON type. The number `1250` and the
string `"1250"` compare differently. An explicit JSON `null` saves a null.
A missing field, multiple matches or an invalid selector fails the capture.
For [JSONPath](assertions.md#selectors) arrays, `[0]` selects the first item
and `[-1]` the last. XPath positions start at one per parent. Header positions
and mock attempt numbers also start at one.

<a id="requests"></a>
## Identify one outgoing request

P29 starts with one call to the active mock. The singular form requires
exactly one recorded call.

```gherkin
And I save the HTTP mock "probe" request field "$.amount" as "capturedAmount"
And the HTTP response field "$.acceptedAmount" should equal "${capturedAmount}"
```

After the second call, both probes have `tag=trial`. Only one has the
ordered values `payment, trial` required by the
[request fixture](../../acceptance/fixtures/requests/bank-probe.yaml).
Each capture filters all calls again. Zero matches or two matching copies
fail, even when they carry identical values. Finish the calls first if the
two captures must describe the same request.

```gherkin
And I save header "X-Channel" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "capturedChannel"
And I save field "$.amount" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selectedAmount"
And the HTTP response field "$.acceptedAmount" should equal "${selectedAmount}"
```

<a id="headers"></a>
## Choose the response or the download

Header names are case-insensitive. Capture requires one value, including
an empty string. A comma inside one value stays intact. A missing header
or repeated values fail. P63 preserves the quotes in the ETag and sends
it on a [conditional read](http-semantics.md#cache) only when explicitly set.

```gherkin
And I save the HTTP response header "ETag" as "validator"
Given I set the HTTP request headers
  | name          | value        |
  | If-None-Match | ${validator} |
When I send an HTTP request to "get-payment"
Then the HTTP response status should be 304
```

P55 selects a saved health response after downloading the receipt. Its
download header remains available and the health response stays selected.

```gherkin
When I select the HTTP response for "health"
And I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"
Then the HTTP download "decoded" SHA-256 should equal "${receiptDigest}"
And the HTTP response field "$.status" should equal "UP"
```

In [P56 and P57](http-downloads.md#ranges) the receipt header describes
the full decoded file. Each byte range and the gzip representation have
their own digests. Keep an independent expected digest as a second check.
