<a id="overview"></a>
# Observe HTTP mocks

A zero count for the bank mock can hide a call to the wrong path. Observe the
whole provider to catch that mistake. Inspect all calls to one mock to catch
a retry that lost its correlation ID. For asynchronous deliveries, choose a
window long enough to detect late duplicates. See the [mock setup](http-mock.md)
and the [payment scenarios](payments.md#run) for the complete examples.
Check [request sizes, retry spacing and service time](http-measurements.md#provider)
on individual attempts.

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
## Pair each attempt with its reply

In [P10](../../acceptance/features/resilience.feature), verify that the retry
for this customer returned the expected ID. In P11 both attempts return 503.

```gherkin
Then the HTTP mock "customer-recovers" attempt 1 should have recorded status 503
And the HTTP mock "customer-recovers" attempt 2 request should match "requests/customer-lookup.yaml"
And the HTTP mock "customer-recovers" attempt 2 should have recorded status 200
And the HTTP mock "customer-recovers" attempt 2 should have recorded header "Content-Type" equal to "application/json"
And the HTTP mock "customer-recovers" attempt 2 recorded body should match "responses/customer.json"
```

Number attempts from one. Zero and out-of-range indices fail. Each step
reads the complete provider journal once and selects events served by the
active mock since activation. Finish the calls before inspecting them.
The request and recorded reply share the same event ID. A missing reply
leaves the request in the sequence. The event's `responseDefinition`
describes what was configured. Reply checks use the event's `response`.

- A status, header or body check requires a completed provider interval
  and a valid recorded status. Compare header names case-insensitively and
  require one exact value. Body checks use [response fixtures](assertions.md)
  for structured JSON or YAML, XML and text.
- WireMock can shorten the logged body silently. StepPort prefers the
  recorded Base64 bytes and checks their length against the static reply
  size. Missing, truncated, inconsistent or oversized bodies fail the body
  check. The decoded limit is 1 MiB within the 4 MiB journal limit.
- A recorded `emptyResponse` or `connectionReset` fault takes precedence
  over a synthetic status such as 200. P32 checks the fault and verifies
  the application's own 502 result independently.

```gherkin
Then the HTTP mock "broken-bank" attempt 1 should have recorded fault "emptyResponse"
```

A recorded response alone cannot establish that the application read it.
Check the payment result and side effects separately.

<a id="sequence"></a>
## Determine call order

P10 and P11 use WireMock response sequences. When exactly one event matches
each state, the recorded mapping IDs, scenario name and required and next
states establish the **matching order**. This works even for two identical
503 replies or a tied timestamp. It does not establish delivery order.
A strictly reversed interval contradicting that chain fails the check.

Without a unique complete chain, multiple attempts require strictly separated
intervals on the same instance. WireMock records a start in `request.loggedDate`
and a duration in `timing.totalTime`, both in milliseconds. Each interval
ends at the sum of those values. Missing timing makes the order unavailable.
Tied boundaries or overlap make it ambiguous. Neither the journal array
position nor the setup order determines the index.

In [P29](../../acceptance/features/mocks.feature) two probes precede a
receipt lookup on another route of the same bank instance.

```gherkin
Then the HTTP mock "probe" should have been called before HTTP mock "receipt"
```

Both mocks must be active and distinct. Each needs at least one event.
All calls to the first mock must end before the first call to the second
mock begins. This check uses one snapshot of one journal.
StepPort rejects comparisons across independent provider clocks.

The [causal test](../../acceptance/testdata/causal/customer_before_bank_test.go)
uses the pinned Playground handler with two isolated servers. It holds the
customer lookup open, checks that the bank received no calls, then releases
the lookup and requires one authorisation. An injected early call verifies
the detector. The test observes arrival at the bank.

<a id="counts"></a>
## Choose a count and a comparison

Build the [current CLI](steps.md#cli) for the numeric form. One journal
read counts calls to the enabled mock since activation. In P69 the bank
has received one call when the test checks it.

```gherkin
Then the HTTP mock "authorize-payment" call count should equal 1
```

Use `call count should equal <calls>` in a Scenario Outline for any
nonnegative integer. The existing forms are still valid. Use
`should not have been called` for zero, `should have been called once` for
one and `should have been called 2 times` for two or more with the right
number. A failed journal read makes the immediate check fail.

Run the [three rows](../../examples/payments/counts.feature) from the repository
root with the [isolated stack and four environment variables](run.md#payment).
Use the ordinary payment configuration with notifications disabled.

```sh
cd acceptance
stepport check --strict ../examples/payments/counts.feature
stepport run ../examples/payments/counts.feature
```

Expect 3 scenarios and 18 steps. A zero amount produces 400 before any
customer lookup. A valid payment needs one lookup. A transient 503 followed
by recovery needs two. Each row uses fresh mocks and its own customer ID.

| Measurement | Exact | Inclusive lower and upper bounds | Unit and scope |
|---|---|---|---|
| Immediate call count | `should equal` | — | Calls on one mock, one read |
| [Window count](#windows) | `should equal` | `at least`, `at most` | Calls since activation through the decision |
| Buffered response or captured request body | `should be` | `at least`, `at most` | Bytes read by the client or captured on one attempt |
| Download | `should be` | Use `within` for a transfer limit | Encoded or decoded bytes |
| Response or attempt elapsed time | — | `within` sets a positive upper bound | Client duration through completion or attempt outcome |
| Response phase | — | `at least`, `at most` | Client milestone from start, or body read duration |
| Service time or retry spacing | — | `at least`, `at most` | Whole milliseconds on the provider clock |

Bounds accept equality. Use a quoted duration such as `"250ms"`. A
[phase measurement](http-measurements.md#client) may be unavailable, for
example the first body byte on an empty response. Measure
[retry spacing](http-measurements.md#provider) between consecutive starts,
beginning with attempt two. A missing sample cannot establish a zero.

For delivery by a deadline, use [arrival](http-mock.md#waiting). For
silence, observe the entire interval. A second window gets its own deadline
and still counts from activation. Keep the action outside every observation.
Use a provider check to catch calls to other routes.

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
overlay only for P14, P15, P39 and P42.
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
The `reply` object describes recorded evidence. A `transition` pair gives
the verified state position and sequence length. The test checks the
[catalogue](../../spec/steps.json) against the examples. Check custom steps
for [conflicts](design.md#grammar) before upgrading.
