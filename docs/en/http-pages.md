<a id="overview"></a>
# Check cursor pagination

[Page scenarios P68–P70](../../acceptance/features/pages.feature) cover
an empty list, a single item and three payments across two pages. P70
saves the IDs from three creation responses before reading the collection.
P17 still uses the unpaginated endpoint.

```gherkin
Given I set the HTTP request query parameters
  | name       | value         |
  | customerId | ${customerId} |
  | status     | DECLINED      |
  | status     | AUTHORIZED    |
  | limit      | 2             |
Then I check HTTP pages from "list-payments" against "pages/multiple.json" within "3s"
```

The [expectation](../../acceptance/fixtures/pages/multiple.json) lists
`ids` and the exact `pageCount`. These two fields are required in a JSON
or YAML [fixture](resources.md#formats). Use up to 1,000 distinct nonempty
string IDs. They define both the expected sequence and the item limit.
Set `sortIDs` to true to sort only the expected IDs in ascending UTF-8
byte order. Otherwise list them in the expected order. StepPort compares
each received ID at its original position. A duplicate, omission or swap
fails. Diagnostics report the page and position without printing IDs.

<a id="limits"></a>
## Control traversal

- `items`, `id` and `next` are [JSONPath selectors](assertions.md#selectors).
  The defaults are `$.items` for one array, `$.id` for one string per item
  and `$.nextCursor` for a single string per page. The empty string ends
  traversal. Only an empty first and final page can contain no items.
- `cursor` names the query parameter, defaulting to `cursor`. Start without
  it. Each next token is opaque data, limited to 2,048 bytes. A repeated
  token or one containing a colon, slash, backslash, space, tab, CR or LF
  fails. StepPort URL-encodes it and retains the original origin, path,
  headers and repeated filters.
- Expect 1 to 100 pages. Each GET requires status 200 and a JSON media
  type. The response body exposed by the transport is limited to 1 MiB
  per page and 8 MiB in total. Lower the total with `maxBytes`. One extra
  byte may be read to detect overflow. Set a positive total timeout up to
  one minute. Each GET also respects the endpoint timeout and cancellation.
- Each read uses a fresh HTTP/1.x connection with the standard transport.
  Redirects and implicit retries are disabled. This assertion consumes
  pending request options, rejects a pending request name and leaves the
  selected response and [history](http-client.md#response) unchanged.

See the [portable cases](../../spec/http-pages.json) and
[independent checks](../../acceptance/pages_test.go). To follow a
single status resource instead, see [report polling](http-reports.md).
