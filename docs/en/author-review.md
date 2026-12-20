<a id="overview"></a>
# Compare six HTTP authoring tasks

Five reference tasks have the same source counts as v0.5.0. The stream
example adds eight lines to show when a read advances and when a check
reuses an event. **We cannot conclude that authors learn or repair tests
faster.** No first-time or experienced authors supplied session data.

<a id="counts"></a>
## Reproduce the counts

Use the [baseline setup](author-baseline.md#release) with Python 3.12
and the pinned parser. Use a full clone with the
[v0.5.0 commit](https://github.com/stepport/stepport-go/commit/a35756e48c8e501871bedfdd561464ed7b9501c3)
and [candidate 7223bd6](https://github.com/stepport/stepport-go/commit/7223bd615c27fd95bfb739a2255b8efc09bfb54a).
In a shallow clone fetch the history first with `git fetch --unshallow origin --tags`.
Run from the checkout root.

```sh
.venv/bin/python -B scripts/compare_http_authoring.py
```

The [offline comparison](../../scripts/compare_http_authoring.py) reads
both commits in temporary directories, matches each version against its own
step catalogue and verifies identical shared inputs. It stops if either
commit is missing. A single value applies to both. Changed cells show
v0.5.0 / 7223bd6.

| Task | Steps | Distinct IDs | Feature lines | Fixture lines | Total lines |
|---|---:|---:|---:|---:|---:|
| health | 3 | 3 | 5 | 1 | 6 |
| P01+P16 | 18 | 9 | 28 | 16 | 44 |
| P27 | 4 | 4 | 10 | 5 | 15 |
| P10 | 22 | 19 | 29 | 14 | 43 |
| P14 | 28 | 14 | 39 | 9 | 48 |
| P49 | 23 / 31 | 16 / 18 | 34 / 42 | 9 | 43 / 51 |

Count a step with a table once. Count all nonblank source lines in the
selected scenario, including tags, headings, its feature preamble,
Background and table rows. P01 and P16 have separate setups. Combine
their step IDs and count each shared file once per task. Include request
and response files, the customer mock and the bank response file when
used. Check the shared YAML configuration for changes but exclude it
from line totals. These counts cover the examples as written, including
the intentional P27 failure. A repair trial uses a separate copy of P01.

<a id="coverage"></a>
## Compare outcomes before shortening a test

Use the [same six defects](author-baseline.md#tasks) on both versions.
See the [compatibility report](http-compatibility.md) for the execution
results, controls and limitations. Health runs on loopback. For the paired
service runs use [Playground c1f05cd](https://github.com/stepport/stepport-playground/commit/c1f05cdbd8203320068a0fecff029c21d0030c02)
from [the independent checks](https://github.com/stepport/stepport-playground/issues/50)
with fresh state for each version.

| Task | What to check with the author |
|---|---|
| Health | A 200 can conceal DOWN. Keep the three-step [health check](learn-http.md#health) with its body fixture. |
| P01 + P16 | Count one bank call. In P16 compare the GET ID to the saved creation ID. A different valid UUID still matches the body template. |
| P27 | Find the 401 and remove the invalid override. Keep the expected 201. The original receiver always rejects the request. |
| P10 | Require 503 then 200 with the same correlation. A second lookup with a different trace can still lead to a 201. |
| P14 | Observe one notification through the complete [window](http-observations.md#windows). A second delivery at 1.8 seconds can escape an immediate count. |
| P49 | Require PENDING before release, PROCESSING, AUTHORIZED, three ordered IDs and EOF. The final status alone misses a skipped event. |

In [P49](../../acceptance/features/streams.feature) splitting each of three
combined checks into a read, type and ID adds six lines. The other two
recheck event 1 after the PUT. Use the [explicit read](http-streams.md#current)
to teach cursor movement. A combined check still consumes one event.

The [attempt table](pilot-attempts.md) shortens the P10 timing block from
seven lines to four. The [existing lookup fixture](pilot-captures.md#every)
also saves three lines on a stable journal. The two experiments overlap.
Do not add their savings. The [P29 table](pilot-captures.md#capture)
needs four lines for two captures but saves both values from one event.
The [response table](pilot-responses.md) takes seven lines for five
checks. Both lists miss a currency change that the full fixture detects.
The receipt outline already shares its expectations. See the
[recommendations](http-decisions.md) before changing a suite.

<a id="sessions"></a>
## Keep human observations separate

First-time authors **n = 0**. Experienced authors **n = 0**. No tasks
were attempted or completed by participants. Discovery, first-pass and
repair times, lookups, editing errors, explanations and missed defects
are unmeasured in both groups. The reference examples cannot establish
adoption or predict these results.

1. Copy only the twelve session rows from the [worksheet](../../examples/http-comparison.csv)
   into a local sheet with its header. Use anonymous codes. Record each
   variant's exact revision and the common service SHA in `service_commit`.
   Alternate the starting version within each experience group and rotate
   the first task. Use the same inputs, time budget and help rules.
2. Give the release group its tagged guides. On the candidate allow the
   [lesson](learn-http.md), [offline search](steps.md#cli), [guided snippets](snippets.md),
   [strict checks](check.md#strict) and [failure details](run.md#details).
   Collect pilot trials separately. The public CLI has no pilot phrases.
3. Add `discovery_s`, `result_ok`, `scope_ok` and `finish_ok` to the local
   copy. For P14 stop the discovery clock when the author first locates
   the exact window check, measured from task handoff. Keep `first_pass_s`
   running to the first correct clean run. Measure `repair_s` from failure
   to verified repair. Count deliberate lookups and edits followed by reruns.
4. Ask what result is checked, which calls count and when the check ends.
   Score each answer independently with 1 for correct, 0 for incorrect
   and blank for unobserved. For P14 expect the notification journal,
   all calls since activation and a final read at or after two seconds
   from step entry for success. Excess can fail earlier. For P49 the PUT
   selects its own reply and leaves the first event current until a read.
5. Follow the [scoring rules](author-baseline.md#record). Report completions
   over attempts and medians per group, variant and task. Count false passes
   only for independently confirmed defects. Keep missing and inconclusive
   trials visible. Store no names, tokens, raw histories or identifying notes.
