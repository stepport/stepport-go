<a id="overview"></a>
# Pilot two ways to inspect completed mock calls

**Keep the existing fixture for P10. Revise the P29 table before adoption.**
The table groups a header and field from the same event, but takes more
lines and changes how later steps use them. Only the test binary registers it.
The CLI, [P10](../../acceptance/features/resilience.feature) and
[P29](../../acceptance/features/mocks.feature) retain their current syntax.

From the repository root, run the [paired blocks](../../httpmock/testdata/capture.feature)
against a local journal, then try the candidates in the full scenarios on the
[disposable stack](payments.md#run). The second command requires Docker.

```sh
go test -count=1 -run '^TestCapturePilot$' ./httpmock
python3 scripts/run_payment.py --pilots
```

| Compared block | Steps | Nonblank feature lines | Shared fixture lines | Journal GETs |
|---|---:|---:|---:|---:|
| P10 original | 11 | 11 | 7 | 15 |
| P10 shorter | 8 | 8 | 7 | 10 |
| P29 original | 2 | 2 | 13 | 2 |
| P29 table | 1 | 4 | 13 | 1 |

Count each fixture once. Include the table heading and data rows. The P10
block runs from the lookup count through the second status, including all
four timing bounds. P29 counts only the two captures or their replacement.
The GETs are measured against controlled WireMock journals. Each inspection
of all calls reads each mapping once (two for P10). Each numbered check reads
the full journal once. These blocks send zero application requests. Setup,
cleanup and later checks are outside the counts. No human timing was measured.

<a id="every"></a>
## P10 · Check each lookup with one fixture

The original includes three checks of the whole set.

```gherkin
And every request to HTTP mock "customer-recovers" should have header "X-Correlation-ID" equal to "${traceId}"
And every request to HTTP mock "customer-recovers" should omit header "Authorization"
And every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"
```

The shorter version starts with these steps.

```gherkin
And the HTTP mock "customer-recovers" should have been called 2 times
And every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"
And the HTTP mock "customer-recovers" attempt 1 should have recorded status 503
```

Keep the timing checks and the ordered second status of 200. Drop the
second attempt's separate request check only for a complete, stable journal.
The [lookup fixture](../../acceptance/fixtures/requests/customer-lookup.yaml)
already requires GET, the customer path, one expected correlation value,
absent Authorization and Idempotency-Key headers and an empty body. Other
fields may be present. The payment result and bank count remain independent.

Both versions rejected all eight fixed defects in the
[recorded cases](../../spec/pilots/captures.json), including a wrong path,
mixed correlations and leaked credentials. Individual checks identify the
header. The fixture reports how many requests matched. When the test
replaced the second request after eight reads, the original caught the
wrong path on its numbered check. The shorter version missed it. Neither
version guarantees a consistent history across reads. The
[attempt pilot](pilot-attempts.md) groups order and timing on one snapshot.

Check one submission at a time when a shared key is retried after failure.
The [Playground replay](https://github.com/stepport/stepport-playground/issues/49)
expects two lookups per correlation, four in total. One `every request`
check with a single trace ID cannot describe both submissions.

<a id="capture"></a>
## P29 · Save two values from one event

After two calls, the [probe fixture](../../acceptance/fixtures/requests/bank-probe.yaml)
selects the request with ordered `tag` values `payment, trial`. The original
selects it twice.

```gherkin
And I save header "X-Channel" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "capturedChannel"
And I save field "$.amount" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selectedAmount"
```

The pilot selects it once. The next assertion now reads a nested value.

```gherkin
And I save values from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selection"
  | source | selector  | key     |
  | header | X-Channel | channel |
  | field  | $.amount  | amount  |
And the HTTP response field "$.acceptedAmount" should equal "${selection.amount}"
```

Require exactly one matching event and a single value per selector.
Use a distinct field key per row. Only after all rows succeed does the
step replace the entire `selection` object. Both variants rejected six
fixed defects, including zero or duplicate matches and reordered or extra
query values. With the second field missing, the original had already saved
the header. The table reported row 2 without printing data and preserved
all previous values.

When the journal replaced a matching event between reads, separate captures
of extra properties combined values from different events. The table kept
both values from the first read. A duplicate arriving after that read
escaped the table and failed the original second capture. Use a separate
[observation window](http-observations.md#windows) for late calls.

A singular request check requires one call in total. `every request`
requires at least one and checks all of them. A numbered check inspects one
ordered attempt. A wrong route can escape all three scopes. Keep
[provider silence and unmatched checks](http-observations.md#scope) separate.
