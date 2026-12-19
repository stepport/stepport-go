<a id="overview"></a>
# Proposed HTTP mock observations

This is the [design for #66](https://github.com/stepport/stepport-go/issues/66).
The phrases below are **drafts**. They are undefined in the current CLI and
Go suite. Use the [HTTP mock guide](http-mock.md) for runnable steps.

In P10 the feature counts two customer lookups. The independent
[Go checks](../../acceptance/authorization_test.go) also check their paths,
correlation IDs and configured replies. How would a consumer detect an
extra request to the wrong path, or a retry that lost its correlation ID?

<a id="scope"></a>
## Observe one provider

Start an observation on a dedicated provider before sending the payment.
Here and below each block illustrates proposed phrases for a particular
check. Place setup before the action and assertions after it.

```gherkin
Given I start observing HTTP provider "bank"
Then the HTTP provider "bank" should have no unmatched requests
And the HTTP provider "bank" should have served only HTTP mock "authorize-payment"
```

Capture a complete baseline of request event IDs. An observation belongs to
one scenario and one provider instance. Reject a second start for that pair.
Compare each full snapshot with the baseline. Count each new ID once, even
if several reads contain it. Identical requests with distinct IDs are separate
attempts. A mapping ID identifies a route and may cover many calls.

Include every new request in that provider's journal, even an unmatched
request or one handled by an unrelated mapping. Do not filter by correlation
before checking for unexpected traffic. An incorrect correlation is itself a
possible failure. The test environment must isolate the provider from other
clients and retain its entire journal through the final read.

| Provider check | Passing evidence |
|---|---|
| No requests | The difference from the baseline is empty. |
| No unmatched requests | Every new event matched some mapping. An empty difference passes. |
| Only the named mock | At least one new event exists and every event belongs to a mapping of that active mock on the provider. |

For example, a POST to `/authorizations/v2` can leave the count for
`/authorizations` at zero and still violate the following P11 check.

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
And the HTTP mock "customer-recovers" attempt 1 should have recorded status 503
And the HTTP mock "customer-recovers" attempt 2 should have recorded status 200
```

Use an explicit trace on the original request as in P04. Both universal
checks require at least one call. Compare header names case-insensitively.
Equality requires one exact value on each request. An empty value still
counts as a present header. Missing header evidence cannot establish absence.
Check the total separately to catch an extra attempt.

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

```gherkin
Then the HTTP mock "notify-customer" call count over "2s" should equal 1
```

Use the [wait rules](assertions.md#wait). Count calls since activation,
including those already visible when the step starts. Start the positive
duration at step entry on a monotonic clock. Read immediately, then poll
only the journal. Include a final bounded read starting at or after the
deadline, including any calls visible to that read. Never repeat the action.

An exact count or maximum can fail early on excess. Success requires the
full window. A minimum can pass as soon as it is reached. Keep the existing
positive wait and negative silence check unchanged. A cancellation or failed
read cannot prove an exact count or silence.

<a id="payments"></a>
## Verify payment outcomes independently

Use the [pinned Playground](payments.md#run) and enable the notification
overlay only for P14 and P15.
Keep the existing Go checks independent of the proposed assertions.

| Scenario | Expected observations |
|---|---|
| P04 | One lookup and one authorisation. Both carry the original trace and omit caller credentials. Verify the customer, amount, currency and trace against the request and 201 response. |
| P10 | Two lookups for the same customer and trace, 503 then 200. One bank request and one authorised payment with status 201. |
| P11 | Two 503 replies, no bank traffic, no payment and HTTP 503 with `CUSTOMER_UNAVAILABLE`. |
| P14 | HTTP 201 and one notification with the saved payment ID and trace. The exact count must catch a late duplicate even after the first delivery satisfied the existing wait. |
| P15 | A declined payment with HTTP 201 and no notification through the last read at two seconds. |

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
## Review the proposal offline

Run this command from the repository root with Python 3.12.

```sh
python3 -B -m unittest discover -s scripts -p 'test_scenarios_observations.py'
```

In the [portable examples](../../spec/http-observations.json), each case
has one provider. Event keys stand for request IDs and `mock: null` means
unmatched. Intervals share a provider clock. Each read pairs elapsed
milliseconds with all visible IDs, an error or a cancellation. Checks give an
operation, arguments and expected outcome. Only `pass` succeeds.

The [offline test](../../scripts/test_scenarios_observations.py) evaluates
synthetic evidence and checks the draft phrases against the
[grammar](design.md#grammar). No step, API, CLI option, configuration or
Playground pin changes. Before registering each phrase, check custom step
conflicts and include the example in a passing payment scenario.
Implementation is tracked in [#67](https://github.com/stepport/stepport-go/issues/67)
through [#70](https://github.com/stepport/stepport-go/issues/70).
