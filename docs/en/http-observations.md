<a id="overview"></a>
# Observe HTTP mocks

A zero count for the bank mock can hide a call to the wrong path. Observe the
whole provider to catch that mistake. Inspect all calls to one mock to catch
a retry that lost its correlation ID. For asynchronous deliveries, choose a
window long enough to detect late duplicates. See the [mock setup](http-mock.md)
and the [payment scenarios](payments.md#run) for the complete examples.

<a id="scope"></a>
## Observe one provider

In [P04](../../acceptance/features/authorization.feature), enable the bank mock
and start observing its dedicated provider before sending the payment.
Run the two assertions after the payment. Each reads the journal once.

```gherkin
Given I start observing HTTP provider "bank"
Then the HTTP provider "bank" should have no unmatched requests
And the HTTP provider "bank" should have served only HTTP mock "authorize-payment"
```

The first step saves the full set of request event IDs. A second start on
the same instance in one scenario fails. Each assertion covers all new IDs
through its own read, including calls with missing or incorrect correlation.
The baseline stays fixed. Identical requests with different IDs count
separately. WireMock can give an unmatched request a synthetic mapping ID,
so StepPort checks `wasMatched` before using that ID.

Use an instance isolated from other clients and retain the full journal
through the last check. A response sequence can have several mappings.

| Provider check | Passing evidence |
|---|---|
| No requests | The difference from the baseline is empty. |
| No unmatched requests | Every new event matched some mapping. An empty difference passes. |
| Only the named mock | At least one new event exists and every event belongs to a mapping of that active mock on the provider. |

For example, a POST to `/authorizations/v2` can leave the count for
`/authorizations` at zero and still violate the following check in P05 and P11.

```gherkin
Then the HTTP provider "bank" should have received no requests
```

<a id="attempts"></a>
## Inspect retries

Mock checks still select all mappings for one activation, including earlier
calls. Existing singular checks and captures require exactly one call.
An explicit request filter must select exactly one call for a capture.
Both zero and multiple matches fail. A filter affects only that check.

```gherkin
Then every request to HTTP mock "customer-recovers" should have header "X-Correlation-ID" equal to "${traceId}"
And every request to HTTP mock "customer-recovers" should omit header "Authorization"
And every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"
```

In P10 and P11, set a trace on the original request. Each `every` check
requires at least one call. Header names are case-insensitive. Equality
requires exactly one matching value per call. An empty header is present.
Missing header evidence cannot establish absence. Check the total separately.

The [lookup fixture](../../acceptance/fixtures/requests/customer-lookup.yaml)
checks the method, escaped path, headers and empty body on both attempts.
Use the [request format](http-mock.md#inspection) for repeated headers, query
values, cookies and body fields. The fixture compares the escaped path as
recorded. For a single path segment containing `a/b`, supply `a%2Fb` in a
fixture placeholder. Routing escapes raw path parameters separately.
The fixture file can be at most 1 MiB. The [unordered comparison limit](assertions.md#extensions)
applies to the entire selection.

In [P29](../../acceptance/features/mocks.feature) both calls match the route,
but only one has the two query values in the required order.

```gherkin
Then I save header "X-Channel" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "capturedChannel"
And I save field "$.amount" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selectedAmount"
```

Each capture reads the mock again and evaluates the fixture once against
that set. The selected header must have one value. A JSONPath or XPath must
return one result. JSON numbers retain their type. Missing request details,
an invalid fixture or an undecodable structured body fail the selection
even when another request matches. Journal order plays no role.

<a id="order"></a>
## Proposed attempt ordering

Only the next two examples are drafts for [#69](https://github.com/stepport/stepport-go/issues/69).
The CLI and Go suite do not recognise these phrases yet.

```gherkin
Then the HTTP mock "customer-recovers" attempt 1 should have recorded status 503
And the HTTP mock "customer-recovers" attempt 2 should have recorded status 200
```

Attempts start at one. Reject zero and fail an out-of-range selection.
Require evidence of a unique sequence on one provider, such as strictly
separated request intervals on one clock. A tied boundary or overlap makes
the order ambiguous without stronger evidence. Missing timing evidence
leaves order unavailable. Journal array position, mock setup order and
timestamps from different servers cannot establish it. To prove the bank
waits for customer approval, hold the lookup open, observe bank silence,
then release the lookup and verify the bank request.

The configured reply describes the mapping. A recorded status needs a
response on the same event ID. An interrupted reply may have a recorded
status and an incomplete body. Neither proves that the application read
the reply. Assert the payment result and side effects independently.

<a id="windows"></a>
## Count over a whole window

P14 replays the authorised payment with the same key before checking the count.

```gherkin
Then the HTTP mock "notify-customer" call count over "2s" should be at least 1
And the HTTP mock "notify-customer" call count over "2s" should equal 1
```

P15 limits calls after a decline, then runs the original silence check.
Each step starts its own window.

```gherkin
Then the HTTP mock "notify-customer" call count over "2s" should be at most 0
```

Use the [wait rules](assertions.md#wait). Count calls since activation,
including those already visible when the step starts. Start the positive
duration at step entry on a monotonic clock. Read immediately, then poll
only the journal. Include a final bounded read starting at or after the
deadline, including any calls visible to that read. Never repeat the action.

Counts are nonnegative integers. An exact count or maximum fails early
on excess and requires the full window to pass. A minimum succeeds as
soon as a complete read reaches the target, including zero on the initial
read. If the target is still unmet after the final read, the step fails.
Cancellation, lost event IDs and read errors fail the check. The original
[wait steps](http-mock.md#waiting) retain their retry rules.

<a id="payments"></a>
## Verify payment outcomes independently

Use the [pinned Playground](payments.md#run) and enable the notification
overlay only for P14 and P15.
The [Go checks](../../acceptance/authorization_test.go) read the journals independently.

| Scenario | Expected observations |
|---|---|
| P04 | One lookup and one authorisation. Both carry the original trace and omit caller credentials. Verify the customer, amount, currency and trace against the request and 201 response. |
| P10 | Two lookups for the same customer and trace, 503 then 200. One bank request and one authorised payment with status 201. |
| P11 | Two 503 replies, no bank traffic, no payment and HTTP 503 with `CUSTOMER_UNAVAILABLE`. |
| P14 | HTTP 201 and one notification with the saved payment ID and trace. The exact count must catch a late duplicate even after the first delivery satisfied the existing wait. |
| P15 | A declined payment with HTTP 201 and no notification through two consecutive two-second windows. |

<a id="failure"></a>
## Handle incomplete evidence

Treat disabled, malformed, oversized or incomplete snapshots as unavailable.
Check totals, duplicate or missing IDs, loss of any previously observed ID
and known retention gaps. A full reset or silent eviction between reads can
escape detection. Never promise completeness on a shared or undersized
journal. Preserve the 4 MiB ceiling per journal read and five-second
administrative timeout. Respect shorter caller deadlines and cancellation.

Report the logical provider, mock, attempt or count and a safe reason.
Omit raw URLs, journal IDs, credentials, field values and payloads from
errors and reports. Stop owned work on every exit. Remove only scenario
mappings and events whose ownership has been verified. Leave unmatched,
pre-existing and foreign events alone. Never reset the provider. Report
cleanup failures separately and discard the isolated stack if necessary.

<a id="offline"></a>
## Check the contract offline

Run this command from the repository root with Python 3.12.

```sh
python3 -B -m unittest discover -s scripts -p 'test_scenarios_observations.py'
```

In the [portable examples](../../spec/http-observations.json), each case
has one provider. Event keys stand for request IDs and `mock: null` means
unmatched. Intervals share a provider clock. Each read pairs elapsed
milliseconds with all visible IDs, an error or a cancellation. Checks give an
operation, arguments and expected outcome. Only `pass` succeeds.

The [offline test](../../scripts/test_scenarios_observations.py) uses
`matches` and `fields` as inputs from fixture comparison and field selection.
It checks the [catalogue](../../spec/steps.json) and keeps proposed attempt
ordering separate. Check custom steps for [conflicts](design.md#grammar)
before upgrading.
