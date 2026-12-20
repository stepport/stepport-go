<a id="overview"></a>
# When can one HTTP check replace another?

Match the selected result, observation period and number of calls first.
Even if two checks always pass and fail together, changing the
[diagnostic category](run.md#details) can affect a report.

Run the [paired inputs](../../spec/http-equivalence.json) and pilot cases
from the repository root without a payment service.

```sh
go test -count=1 -run 'Equivalence|Pilot' ./httpclient ./httpmock
```

The [client tests](../../httpclient/equivalence_test.go) run each spelling
in a separate Godog scenario. They select an earlier response while a newer
one is available. Status 0 in the inputs means no selection. The
[mock tests](../../httpmock/equivalence_test.go) restart the clock and
journal for each check. Each sample is the number of calls visible at that
read. A value of −1 injects a transient read failure. These comparisons
need no application requests.

<a id="response"></a>
## Compare two pairs on the same response

Read each suffix after `Then the HTTP response`. Use a completed, buffered
response, including a 503. Without one, all four checks with valid inputs
fail with `selection`.

| Pair | Shared behavior | Counterexample |
|---|---|---|
| `body should be empty` and `body should be 0 bytes` | Same verdict. Both require zero bytes read. | One space fails both. The first has the generic `step` category. The second reports `mismatch` with expected 0 and actual 1 byte. |
| `time should be within "5ms"` and `time for "completion" should be at most "5ms"` | Same verdict and comparison for any positive literal Go duration. Both measure from send to end of body. Exactly 5 ms passes. One ns more produces `mismatch` in ns. | Only the phase accepts `"0s"`. A zero sample passes it. A 1 ns sample fails it. The total time form rejects that limit in strict validation and fails with `step` at runtime. |

Both pairs require plain steps. The CLI rejects an extra table as
`argument`. In native Godog, the empty and total time handlers ignore the
extra table in the negative test. The byte and phase handlers reject it.
Keep malformed inputs out of any substitution.

<a id="families"></a>
## Compare the seven measurement families

All [bounds](http-observations.md#counts) include equality. A measured
number outside its bound gives `mismatch`. Missing evidence cannot prove zero.

| Family | Inputs and selection | Limit of the substitution |
|---|---|---|
| Immediate count | One journal observation since activation of one mock. Numeric equality accepts any nonnegative count. | Equivalent to the natural forms for zero, once or N times (N ≥ 2). Later calls escape all forms. |
| Window count | Same scope, positive duration from step entry. Exact or maximum needs the final read to pass. Excess fails early. A minimum can pass immediately, even for zero. | Silence agrees with a maximum of zero on complete histories. An arrival check can retry a transient error. A window minimum fails on that read. |
| [Body bytes](http-measurements.md#client) | Exact, minimum or maximum from 0 through 2⁶³−1. Use the selected response (1 MiB cap) or one ordered mock attempt from 1. | A declared length can differ from bytes read. A missing request capture gives `unavailable` even for zero. |
| [Download](http-downloads.md#limits) | Exact encoded or decoded size of the latest completed download. Transfer limits span 0–64 MiB. | `within` limits a new GET. A size check reads existing evidence. Automatic decoding can leave the encoded size `unavailable`. |
| Elapsed time | Positive upper bound on the selected response or the current explicit attempt. | A timeout can meet the attempt budget and leave no completed response (`selection`). |
| Response phase | Nonnegative minimum or maximum on one selected response. | Body read starts at final headers. Completion includes time to headers. An empty body has no first body byte (`unavailable`). |
| [Service time and spacing](http-measurements.md#provider) | Nonnegative whole ms on one provider clock. Service needs one completed attempt. Spacing needs consecutive starts from attempt 2. | A 123 ms service time and a 159 ms start interval leave 36 ms after the reply. A missing attempt gives `selection`. Ambiguous order or tied starts for spacing give `unavailable`. |

At 0, 50 and 100 ms, a journal showing 1, 1 and 2 calls passes an immediate
count of one and a minimum of one on the first read. Exact and maximum
counts of one both fail on the final read. A drop from 1 to 0 fails the
window for lost evidence (`step`). Check [other routes](http-observations.md#scope)
separately. See the [measurement cases](../../spec/http-measurements.json)
for individual boundaries.

<a id="pilots"></a>
## Classify the three pilots

These alternatives run only in tests. The paired cases compare the same
observations. A matching verdict alone does not guarantee the same writes,
reads or failure details.

| Pilot and paired inputs | Where verdicts agree | Counterexample and failure |
|---|---|---|
| [Attempts](pilot-attempts.md) · [18 cases](../../spec/pilots/attempts.json) | P10 count, status and optional timing bounds on a complete, stable journal. One consecutive row per completed call, starting at 1. | One read misses later duplicates. Wrong row count gives a generic error. A violated bound retains `mismatch` and identifies the row, attempt and column. |
| [Response](pilot-responses.md) · [15 cases](../../spec/pilots/response.json) | Same selected response and 1–32 literal checks, inline or in a file. Field checks require JSON. | The first failed row gives a generic error with the property. Both lists miss a BRL to USD change that the full fixture catches. |
| [Requests and captures](pilot-captures.md) · [cases](../../spec/pilots/captures.json) | P10 checks every request against one fixture on a stable, nonempty journal. Keep count and order. P29 needs exactly one matching request and one value per selector. | Replacing the second request after eight reads escapes the shorter P10 block. P29 saves one object atomically. If row 2 fails, it reports the row and saves nothing. Separate captures already saved the header. A duplicate after the table's single read can escape detection. |
