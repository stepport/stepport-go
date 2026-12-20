<a id="overview"></a>
# Fixtures and templates

Use a file for reusable data or a labelled Doc String for a single request.
This example uses the [payment configuration](../../acceptance/stepport.yaml)
and the [payment services](payments.md#run).

```gherkin
Scenario: Authorise a payment with an inline body
  Given I generate a UUID as "customerId"
  And the HTTP mock "get-customer" is enabled
  And the HTTP mock "authorize-payment" is enabled
  And I set the HTTP request headers
    | name             | value     |
    | X-Correlation-ID | ${uuid()} |
  When I send an HTTP request to "create-payment" with body
    """yaml
    customerId: "${customerId}"
    amount: 1250
    currency: BRL
    """
  Then the HTTP response status should be 201
  And the HTTP response body should match "responses/payment-created.json"
```

Header overrides apply only to the next send. Use unique, case-insensitive
names and non-null scalar values. For a file, replace the When step and
its Doc String with the following step.

```gherkin
When I send an HTTP request to "create-payment" using "requests/payment.json"
```

<a id="formats"></a>
## Choose a format

Set `fixtures` in `stepport.yaml` relative to the test working directory
or use an absolute root. Supply a relative file name with forward slashes.
Parent segments, absolute paths, non-regular files and symlinks escaping
the root are rejected. [Multipart files](http-forms.md#multipart) use
the same path rules and preserve arbitrary bytes. The following formats
for fixtures and Doc Strings accept UTF-8 input up to
1 MiB. Structured documents allow up to 128 nested containers or elements.

| File | Doc String label | HTTP request |
|---|---|---|
| `.json` | `json`, `application/json` | `application/json` |
| `.yaml`, `.yml` | `yaml`, `yml`, `application/yaml`, `text/yaml` | `application/json` |
| `.xml` | `xml`, `application/xml`, `text/xml` | `application/xml` |
| `.txt`, `.text` | `text`, `txt`, `text/plain` | `text/plain; charset=utf-8` |

JSON and YAML accept one document with unique string keys. Numbers retain
their JSON spelling as `json.Number`. In YAML, quote numeric identifiers.
Plain `true` and `false` are booleans. `null`, `~` and empty values mean null.
Dates, `yes`, `no` and quoted scalars are strings. Anchors, aliases, merge
keys, explicit tags and non-JSON numeric forms such as `0xff` are rejected.
Use JSON or YAML expectations for JSON responses.

XML 1.0 expands ordinary attribute values and text, including CDATA, with
XML escaping. Prefixes must be declared. Namespace bindings are static.
The default namespace applies to elements only. Attributes with duplicate
expanded names and DTDs are rejected. Formatting can change.

<a id="expressions"></a>
## Resolve a value

In a JSON or YAML string, `${customer.id}` or `${products[0].id}` as the whole
value retains its type, even for objects, arrays and null. Surrounding text,
XML, paths, headers and object keys require non-null scalars. Resolved keys
must be unique. A placeholder cannot produce an empty key. Arrays use
zero-based indexes. Missing references fail.

Use `${env.APP_URL}` for an environment string, `${uuid()}` for a v4 UUID
and `${now()}` for UTC time in RFC 3339 with up to nine fractional digits.
Use `$$` for one dollar sign. `$${customerId}` produces literal `${customerId}`.
Results are data and are never expanded again. Object entries are evaluated
in sorted source-key order and array items in order. For reproducible values
use [the scenario clock and random source](core.md#state).

<a id="extensions"></a>
## Use resources in an extension

Register a zero-argument function in `Register`. Function names are unique
across the suite, start with an ASCII letter or underscore and may also
contain digits. Built-in names are reserved. Recursive calls fail.
Keep functions free of external side effects. XML is processed token by
token, so a function can run before a later syntax error is detected.

```go
r.Function("customerLabel", func(sc *stepport.Scenario) (any, error) {
    return sc.Interpolate("customer-${customerId}")
})
```

Use `${customerLabel()}` in a fixture. In a step, `sc.Load(name)` and
`sc.Inline(args)` return a `Resource` with `Format` and `Value`. The latter
accepts an unlabelled Doc String as text or a Data Table as an ordered
`[]any` of `map[string]any` rows. The first row defines unique nonblank
literal column names without `$`. Supply at least one data row of the same
width. Cells start as strings, then whole placeholders can supply typed values.

Use `sc.Render(value)` for a tree and `sc.Interpolate(text)` for text.
Mark configuration fields passed to these methods with `stepport:"template"`
so that environment values remain literal. Avoid secrets in features.
See the [resource cases](../../spec/resources.json) and
[template cases](../../spec/templates.json).
