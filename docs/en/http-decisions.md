<a id="overview"></a>
# Which HTTP steps should I teach first?

Start with the [three-step health check](learn-http.md#health). Send one
request, check its status and compare the complete body. Then use P01 and
P16 to teach a payment, one bank call and the identity of the retrieved
payment. A valid UUID alone can belong to another payment.

Keep every existing step. **No deprecation candidates** emerged from the
[six tasks](author-review.md#counts) or [compatibility checks](http-compatibility.md#controls).
Five tasks kept the same size. P49 uses eight more lines to make reads
and repeated checks visible. No author sessions measured the effect on
learning or repair time.

<a id="choices"></a>
## Choose by the evidence you need

| Question | Recommended path | Convenience or limit |
|---|---|---|
| Is the body empty? | Use `empty` for absence and `0 bytes` for a numeric budget. Keep both. | A space fails both. [Diagnostics differ](http-equivalence.md#response). A size cannot check content. |
| Did the response finish in time? | Use `within` for a positive total. Choose the completion phase for a zero limit or a lower bound. | Retain both. A failed attempt may have a duration and no response. Separate time to headers, first byte and body read. |
| How many calls occurred? | Use a [numeric count](http-observations.md#counts) for an Examples column. | Keep natural zero, once and N times (N ≥ 2) for a fixed count. All see one snapshot of the active mock. |
| Can another call still arrive? | Use a [window](http-observations.md#windows) for silence, an exact count or a maximum. Use a minimum for progress. | Reject an immediate substitute for P14. A minimum can pass early. An arrival check may retry a read error. Observe other routes at provider level. |
| Which clock and bytes matter? | Measure [provider service and spacing](http-measurements.md#provider) on ordered attempts. Use the captured request or the selected body for bytes. | Spacing starts at the previous start. Preserve whole milliseconds and inclusive bounds. Missing evidence cannot establish zero. |
| Which result is active? | Check a [named status](http-client.md#selection) to preserve the selection. Select explicitly for a field or body. | Keep [captures](http-captures.md) for reuse. A completed download has its own headers and encoded or decoded count. Keep the transfer cap and an independent digest check. |
| Does this step advance the stream? | Teach a [read and separate checks](http-streams.md#current) for SSE. Recheck the current event after another action. | Retain the combined step for one read with type and ID. Require ordered IDs, states and end of stream. Reject checking just the last state. |

See the [seven measurement families](http-equivalence.md#families) for
limits and failure categories.

<a id="pilots"></a>
## Keep the experiments out of the public catalogue

| Candidate | Decision and reason |
|---|---|
| [Completed attempts](pilot-attempts.md#comparison) | **Experimental.** P10 falls from seven lines to four. P11 grows from three to four. Try only on a complete, stable journal in consecutive order from 1. One read can miss a replacement or a late call. Keep the count, order and time bounds visible. |
| [Response table](pilot-responses.md#payment) | **Reject as a general replacement.** Five checks become seven lines. Both versions miss a changed currency. Prefer individual checks plus the existing body fixture. |
| [Response file](pilot-responses.md#receipts) | **Experimental.** Keep the existing outline for receipts. Revisit a file if independent scenarios repeat the same contract and authors can locate a failure in it. |
| [Every request](pilot-captures.md#every) | **Recommend the existing fixture** for identical checks across a stable, nonempty history. P10 falls from eleven lines to eight. Keep the count and numbered replies. Reject the substitution on a changing journal. |
| [Multiple captures](pilot-captures.md#capture) | **Experimental.** P29 grows from two lines to four. A single read saves an object atomically. Separate steps can retain an earlier value on later failure. Keep individual captures until the intended write and duplicate behavior is clear. |

<a id="examples"></a>
## Change one decision at a time

Use the surrounding setup from the linked scenarios. Each pair shows
the original excerpt first and the alternative second. Choose the version
that fits the next check.

For [one bank call](../../acceptance/features/pages.feature), use the
second form if you plan to vary the number across rows.

```gherkin
And the HTTP mock "authorize-payment" should have been called once
```

```gherkin
And the HTTP mock "authorize-payment" call count should equal 1
```

After [polling in P71](../../acceptance/features/reports.feature), the first
version selects the POST. The second preserves the terminal GET, so the
next status check expects 200. Keep explicit selection when the next
field belongs to the POST. The full P71 uses both forms. It verifies
COMPLETED on the GET before selecting the POST to check PENDING.

```gherkin
When I select the HTTP response for "submission"
Then the HTTP response status should be 202
```

```gherkin
Then the HTTP response status for "submission" should be 202
And the HTTP response status should be 200
```

For the [first event](../../acceptance/features/streams.feature), replace
the combined step with one read and two checks. To inspect that same
event again, repeat only the checks.

```gherkin
Then HTTP stream "progress" should deliver event "payment" with ID "${customerId}-1"
```

```gherkin
When I read the next SSE event from HTTP stream "progress"
Then HTTP stream "progress" event type should equal "payment"
And HTTP stream "progress" event ID should equal "${customerId}-1"
```

<a id="rollback"></a>
## Verify and undo a change

Keep the original feature, fixtures and module pin together. Compare
both versions in separate clean runs with the same defect, request counts,
selection, observation window and reports. Restore the original files and
pin together if coverage, side effects or diagnostics change unexpectedly.
Never resend a payment to check an assertion or shorten a window to save time.

Before proposing a removal, establish a supported equivalent and clear
diagnostics, collect [author feedback](author-review.md#sessions) and review
compatibility and SemVer impact in a separate decision. Can new authors
predict when P14 ends? Can experienced authors locate a bad retry row
faster? Those questions remain open. This review authorizes no removal,
release or publication.
