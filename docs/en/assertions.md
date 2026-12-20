<a id="overview"></a>
# Compare responses

Use a [fixture](resources.md) to check a JSON body. Use a field step to
compare a single value or save it for later.

```gherkin
Then the HTTP response body should match "responses/payment-created.json"
And the HTTP response field "$.status" should equal "AUTHORIZED"
And I save the HTTP response field "$.id" as "paymentId"
```

For [response bodies](http-client.md#response), the step accepts JSON, YAML,
XML and text fixtures. JSON and YAML use the rules below. By default, object keys
must match exactly, array order matters and types must agree. Numbers compare
by exact decimal value, so `1` equals `1.00` and differs from `"1"`. Failures
report the first difference in sorted key or array order, for example
`$.amount: expected 1251, got 1250`. String values and details under sensitive
keys are hidden. Long paths are abbreviated.

<a id="matchers"></a>
## Write an expectation

A matcher occupies an entire string value. In YAML, quote it.

```json
{
  "id": "#{uuid}",
  "customerId": "${customerId}",
  "currency": "#{regex:^[A-Z]{3}$}",
  "amount": "#{number}",
  "status": "AUTHORIZED",
  "error": "#{absent}"
}
```

- `#{ignore}` requires the field and accepts any value, including null.
  `#{notNull}` requires a non-null value. `#{absent}` only applies to an object
  field and rejects a present null. Use `null` or `#{null}` for an explicit null.
- `#{number}`, `#{string}`, `#{boolean}`, `#{array}` and `#{object}` check types.
  `#{uuid}` checks the 8-4-4-4-12 hexadecimal form. `#{datetime}` accepts
  RFC 3339 with uppercase T and Z or an offset, and up to nine fractional digits.
- `#{regex:...}` searches a string using Go regular expressions. Anchor with
  `^` and `$` for a full match. Invalid or unknown matchers fail.
- Write `##{ignore}` for literal `#{ignore}`. Values supplied by placeholders
  remain data even when they contain matcher syntax.

<a id="options"></a>
## Adjust one fixture

In `stepport.yaml`, use a clean path relative to the fixture root. Choose only
the options needed for that file. They apply recursively.

```yaml
assertions:
  fixtures:
    responses/summary.json:
      allowExtraFields: true
      unorderedArrays: true
      numberTolerance: "0.01"
      timeTolerance: 25ms
```

Extra object fields are allowed with `allowExtraFields`. Arrays still require
equal lengths. Unordered matching assigns a distinct actual item to each
expected item, including duplicates. It checks up to 65,536 candidate pairs
per comparison, including nested arrays. An array of 256 uses the full budget.

Both tolerances are absolute, non-negative and inclusive. Quote the decimal
tolerance to preserve precision. Numeric comparison accepts up to 4096 bytes
per number and explicit exponents from −4096 to 4096. A positive time tolerance
compares RFC 3339 timestamps as instants across offsets. Zero keeps exact
string equality. Set `literal: true` to disable matcher syntax for the file.

<a id="selectors"></a>
## Select fields

The HTTP field steps require exactly one result. Zero or multiple results
fail. A selected JSON null counts as one result. `should equal` compares a
literal string or a typed whole placeholder, without matchers or tolerances.

- JSONPath supports the RFC 9535 root `$`, child names, quoted names,
  array indices and wildcards. Try `$.items[-1].id` or `$['a.b'][*]`.
  Indices start at zero and negative indices count from the end. Object
  wildcards use UTF-8 key order. Filters, slices, unions and recursive descent
  are unsupported.
- XPath supports absolute child paths, `*`, one-based positions per parent,
  a final attribute or `text()`. Try `/receipt/line[2]/@id`. Elements return
  all descendant text concatenated. `text()` selects direct text nodes.
  Unprefixed names match no namespace. Use the Go API for prefix bindings.
  Descendant searches with `//` and other predicates are unsupported.

`stepport.JSONPath(value, path)` and `stepport.XPath(document, path, namespaces)`
return all matches in order, including an empty slice for no matches.
Invalid expressions return errors. Both allow up to 4096 bytes and 128 child
steps. JSONPath limits cumulative selections to 1,048,576 nodes.

<a id="wait"></a>
## Wait for a condition

These defaults apply to [HTTP mock waits](http-mock.md#waiting) and custom
steps. Both settings require positive durations. The interval starts after
each read finishes. An explicit duration overrides the default for one wait.

```yaml
assertions:
  wait:
    timeout: 5s
    interval: 50ms
```

In a custom step, run the action once. Put only a repeatable read in the
callback. Here `countReceipts` reads the current count from your service.
A missing receipt can still arrive. An extra receipt fails immediately.

```go
return sc.Eventually(ctx, 0, func(readCtx context.Context) error {
    count, err := countReceipts(readCtx)
    if err != nil {
        return err
    }
    if count == 0 {
        return stepport.Pending(errors.New("receipt not available"))
    }
    return sc.Match(1, count, stepport.MatchOptions{})
})
```

- `Eventually` reads immediately. Only a direct `stepport.Pending(err)` result
  requests another read. `Pending(nil)` succeeds. The deadline includes reads.
  A timeout reports the last completed difference with credentials masked.
- `Consistently` takes the same arguments. Every read must succeed, including
  one started at the end of the window. The configured timeout bounds each
  read and limits how far the final check can extend the window.
- In Go, zero selects the default duration. Pass the callback context to I/O.
  Cancellation is cooperative and the caller's earlier deadline takes priority.
  `WithClock` controls scenario data independently of elapsed time.

Keep writes and destructive reads such as consuming a message outside both
callbacks. See the [portable timing cases](../../spec/waits.json).

For [Redis and PostgreSQL waits](persistence.md#observations), keep actions
outside the check. In a custom reader, call `sc.PrepareFixture(name)` once
before waiting. It resolves a text, JSON or YAML expectation once and
returns a predicate for successive observations in the same scenario.
Only `false, nil` means an ordinary difference. Stop on any error. Each
observation gets its own comparison budget.

<a id="extensions"></a>
## Extend the checks

Register a deterministic predicate once per suite in `Register`. It receives
a copy and may run more than once for unordered arrays.

```go
r.Matcher("paymentCode", func(value any) bool {
    return value == "AUTHORIZED" || value == "DECLINED"
})
```

Use `#{paymentCode}` in a fixture. In a step, call `sc.MatchFixture(name, actual)`
for a file or `sc.Match(expected, actual, stepport.MatchOptions{})` for decoded
values. Use `Literal: true` for expectations obtained from a service.

Use `sc.MatchFixtureCandidates(name, candidates)` to compare a set of decoded
values with one JSON or YAML fixture. It resolves placeholders once and returns
matching zero-based indices in input order. No matches is a valid result.
An invalid fixture, candidate or comparison fails the entire selection.
Unordered arrays share the limit of 65,536 candidate pairs across the set.

See the portable [comparisons](../../spec/assertions.json) and
[selectors](../../spec/selectors.json).
