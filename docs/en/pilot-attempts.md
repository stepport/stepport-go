<a id="overview"></a>
# Pilot a table for completed attempts

**Keep the retry table for further evaluation in P10.** It aligns two
statuses and four time bounds in four lines. Prefer the three existing
checks in P11. No pilot phrase is registered in the CLI or library.

From the repository root, run the offline comparison and then the three
pilots against a fresh [payment stack](payments.md#run). Run the stable
suite separately on the same [pinned service](../../scripts/run_payment.py).

```sh
go test -count=1 -run '^TestAttemptPilot(Cases|Wire)$' ./httpmock
python3 scripts/run_payment.py --pilots
python3 scripts/run_payment.py
```

<a id="comparison"></a>
## Compare the same evidence

These seven checks in [P10](../../acceptance/features/resilience.feature)
cover the count, order and provider times. The excerpt leaves out the
independent request, header, body and bank assertions.

```gherkin
And the HTTP mock "customer-recovers" should have been called 2 times
And the HTTP mock "customer-recovers" attempt 1 should have recorded status 503
And the HTTP mock "customer-recovers" attempt 1 service time should be at least "50ms"
And the HTTP mock "customer-recovers" attempt 1 service time should be at most "2s"
And the HTTP mock "customer-recovers" attempt 2 should start at least "50ms" after the previous attempt started
And the HTTP mock "customer-recovers" attempt 2 should start at most "2s" after the previous attempt started
And the HTTP mock "customer-recovers" attempt 2 should have recorded status 200
```

The [pilot feature](../../httpmock/testdata/attempts.feature) replaces just
those checks. Both versions keep the same setup and fixtures.

```gherkin
And the HTTP mock "customer-recovers" should have these completed attempts
  | attempt | status | service min | service max | gap min | gap max |
  | 1       | 503    | 50ms        | 2s          |         |         |
  | 2       | 200    |             |             | 50ms    | 2s      |
```

| Block | Individual lines | Table lines | Logical journal reads | Payment POSTs |
|---|---:|---:|---:|---:|
| P10 · 503 → 200 | 7 | 4 | 7 → 1 | 1 |
| P11 · 503 → 503 | 3 | 4 | 3 → 1 | 1 |
| Same key, two submissions, final count and statuses | 5 | 6 | 5 → 1 | 2 |

Count nonblank lines including the heading and data rows. The comparison
counts reads on a fixed completed journal, excluding setup and cleanup.
An individual count reads each mapping separately on WireMock. Each
numbered check and each table reads the full journal once. A loopback
proxy counts the actual POSTs in the live pilot.

<a id="rules"></a>
## Read one snapshot

Validate every row before reading. Keep the six headings in order. Use one
row per call since activation, numbered from 1 with mandatory recorded
status 100–599. Blank time cells skip that bound. Use inclusive, nonnegative
Go durations in whole milliseconds. A minimum cannot exceed its maximum.
Service time measures the provider interval. Gap measures consecutive
starts on that clock, starting at row 2. Tied starts cannot establish a gap.

The [test-only step](../../httpmock/attempt_pilot_test.go) requires the exact
row count and [unambiguous order](http-observations.md#order) from observed
transitions or distinct, non-overlapping intervals. An incomplete journal,
fault or missing reply fails. A single read cannot reveal a replacement
before that read or a later duplicate. Keep provider observation and the full
[time window](http-observations.md#windows) independent. Never repeat a send
to make an assertion pass.

<a id="replay"></a>
## Separate submissions from attempts

The [Playground check](https://github.com/stepport/stepport-playground/issues/49)
uses the unavailable customer and verifies two 503 replies per correlation
with no stored payment, bank traffic or notification over two seconds. The
pilot uses a fresh customer and four ordered 503 mappings to distinguish
fast retries on a millisecond clock. It sends the same input and key twice.
After the first submission check two requests against the first correlation.
After the second, check four total and verify attempts 3 and 4 against the
new correlation. Check provider history for lost events, bank silence and
each application response separately.

The [18 paired cases](../../spec/pilots/attempts.json) agree on four passes
and fourteen failures. Nine malformed tables fail before a read. A 49 ms
start gap reports row 2, attempt 2, column `gap min`, expected 50 ms and
observed 49 ms. Individual checks point directly to the failing feature line.
These are automated results. Human diagnosis times remain unmeasured.

Compare the [response checks](pilot-responses.md) and [mock captures](pilot-captures.md)
before choosing what to group. Keep all individual steps available.
