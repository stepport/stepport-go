<a id="overview"></a>
# Pilot grouped response checks

**Keep individual checks and body fixtures.** Five payment assertions take
seven lines as a table. Both miss a currency change that the existing body
fixture catches. The pilot phrases run only in the [Go tests](../../httpclient/response_pilot_test.go).
The CLI and the [original scenarios](payments.md) keep their existing grammar.

Run the first command for loopback receipts and recorded observations. Use
the second for all three pilots on the [disposable payment stack](payments.md#run).

```sh
go test -count=1 -run ResponsePilot ./httpclient
python3 scripts/run_payment.py --pilots
```

<a id="payment"></a>
## Check a payment once

The [paired feature](../../httpclient/testdata/pilot/responses.feature)
generates a customer ID, enables two mocks and submits the
[payment](../../acceptance/fixtures/requests/payment.json) once. It runs
both lists on that response so a comparison never requires a second POST.

```gherkin
Then the HTTP response status should be 201
And the HTTP response header "Content-Type" should equal "application/json"
And the HTTP response field "$.status" should equal "AUTHORIZED"
And the HTTP response body should be at most 256 bytes
And the HTTP response time for "completion" should be at most "5s"
And the selected response should satisfy
  | property            | comparison | expected         |
  | status              | exactly    | 201              |
  | header Content-Type | exactly    | application/json |
  | field $.status      | exactly    | "AUTHORIZED"     |
  | bytes               | at most    | 256              |
  | completion          | at most    | 5s               |
```

Keep the bank count and the [full body fixture](../../acceptance/fixtures/responses/payment-created.json)
in both variants. The fixture checks the ID, customer, amount, currency and
decision. Changing only BRL to USD leaves the decision, status, content type,
length and elapsed time intact. The fixture reports `$.currency`. The pilot
includes the separate decision check to measure the cost of a field assertion.

<a id="receipts"></a>
## Share a receipt contract

The `fixed` and `streamed` profiles deliver the same four bytes. Check each
response after completion with these steps.

```gherkin
Then the HTTP response status should be 200
And the HTTP response header "Content-Type" should equal "text/plain; charset=utf-8"
And the HTTP response body should be 4 bytes
And the HTTP response time for "completion" should be at most "2s"
```

One pilot line moves the same four checks to [receipt.json](../../httpclient/testdata/pilot/receipt.json).

```gherkin
Then the selected response should satisfy "receipt.json"
```

A four-byte response such as `FAIL` still meets the size requirement. Check
the content separately when it matters. Keep the [P35 timing bounds](http-measurements.md#client)
to distinguish a delayed first byte from delayed completion.

<a id="rules"></a>
## Read a row

Both forms validate 1–32 rows before inspecting the selected buffered
response. The table needs the three headings shown above in that order.
The file contains ordered triples of strings under the pilot fixture root.
It uses the [bounded fixture reader](resources.md) and a relative path to
a JSON file. Invalid files, paths outside the root, extra tables or Doc
Strings on a file step and malformed rows fail. The pilot checks fields
in JSON only. Use individual field checks for YAML responses. Literals
use the existing numeric limits, even inside arrays, with no interpolation.

| Property | Comparison | Meaning |
|---|---|---|
| `status` | `exactly` | Integer 100–599 |
| `header Name` | `exactly` | Case-insensitive name, one exact string. Missing and repeated values fail. |
| `field $.path` | `exactly` | One JSONPath match and a JSON literal. A number differs from a string. A selected null matches `null`. Missing and multiple matches fail. |
| `bytes` | `exactly`, `at least`, `at most` | Body bytes read, including zero for an empty body |
| `completion`, `first body byte` | `at least`, `at most` | Nonnegative Go duration with units, measured from request start. An empty body has no first byte. |

Bounds are inclusive. Execution stops at the first failure. Diagnostics
such as `file row 3: bytes mismatch` identify a one-based data row and
property without exposing header values, bodies, selectors or paths.

<a id="results"></a>
## Compare coverage and reading effort

Count nonblank assertion lines including headings. The payment adds four
setup and send lines, a fixture check and a bank count to either variant.
Each receipt needs one GET. The two shared profiles use a single Scenario
Outline, so the four existing checks are already written once.

| Check | Individual lines | Table lines | External expectation |
|---|---:|---:|---|
| Payment | 5 | 7 | Both retain the five-field body fixture |
| Shared receipt | 4 | 6 | 1 feature line plus 6 JSON lines, including 4 checks |
| Empty receipt | 1 | 3 | None |

The [15 paired cases](../../spec/pilots/response.json) agree on five
passes and ten failures, covering status, missing or repeated values,
JSON types, UTF-8 length, timing and unavailable evidence. Tests select
an earlier named response and verify that its history and saved values survive
success and failure. Changing each shared receipt property separately also
fails the matching file row. The live run requires one payment POST and three
receipt GETs. The loopback server counts all three GETs independently.

- **Keep** individual steps and strict body fixtures for their coverage and
  direct failure locations. The empty receipt needs only one step.
- **Discard** this general table. The [retry table](pilot-attempts.md)
  lines up comparable attempts. Here each row needs different rules and
  the table adds two lines with no additional detection.
- **Revise** the file idea only if several independent features repeat a
  contract. Show the checks at the call site before considering adoption.
  Here the outline already removes repetition.

These counts describe examples and automated checks. [Human learning and
diagnosis times](author-baseline.md) remain unmeasured.
