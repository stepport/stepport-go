<a id="overview"></a>
# Compare HTTP test authoring with v0.5.0

Can a new author catch a duplicate without reading the whole catalogue?
Use the same tasks and defects for both versions. [Copy the comparison sheet](../../examples/http-comparison.csv)
locally. The six corpus rows describe the original examples. The session rows
are blank templates. **No participants have been observed yet (n = 0).**
There are no measured learning times, repair times or false-pass rates.

<a id="release"></a>
## Reproduce the reference environment

Use the [clean installation](getting-started.md#consumer). Check the CLI with
`go version -m` and the library with `go list -m` in that module. The reference
run used Go 1.26.12 on Linux and Windows with Godog v0.16.0 and no local replacement.

- [StepPort Go v0.5.0](https://github.com/stepport/stepport-go/releases/tag/v0.5.0) · `a35756e48c8e501871bedfdd561464ed7b9501c3`
- `github.com/stepport/stepport-go` · `github.com/stepport/stepport-go/cmd/stepport`
- Module checksum in both installations · `h1:xz3bCzudP6xqrjr2/VAY/uKMC2ZLBlBVO6RoaE+O8q0=`
- [Playground](https://github.com/stepport/stepport-playground/tree/32356f1fb97abb5fa043a48d43616f5cdcfe7830) · `32356f1fb97abb5fa043a48d43616f5cdcfe7830` · WireMock 3.13.2-3

From the **current checkout** root, use Git and Python 3.12. Fetch the tag once with
`git fetch origin tag v0.5.0` if missing. Use one block below. Skip the first two
lines if the project's Python dependencies are already installed.

```sh
python3 -m venv .venv
.venv/bin/python -m pip install --only-binary=:all: --require-hashes -r scripts/requirements.txt
.venv/bin/python -B scripts/measure_http_baseline.py
```

```powershell
python -m venv .venv
.venv\Scripts\python.exe -m pip install --only-binary=:all: --require-hashes -r scripts/requirements.txt
.venv\Scripts\python.exe -B scripts/measure_http_baseline.py
```

After setup the [measurement](../../scripts/measure_http_baseline.py) works offline.
It reads a Git archive in memory and verifies its commit. A missing or different
tag stops the measurement. No checkout, Docker service or telemetry is involved.

<a id="counts"></a>
## Read the counts

Compile the tagged Gherkin. Include Background steps once for each scenario.
A step with a table or Doc String counts once. Match against the tag's grammar
and count distinct IDs regardless of argument values. Keep the health example
and the P01 replay out of the HTTP totals.

| Sample | Scenarios | Steps | Distinct IDs |
|---|---:|---:|---:|
| HTTP without intentional failures | 72 | 889 | 93 |
| Intentional failures P25–P27 | 3 | 11 | 6 |
| All HTTP | 75 | 900 | 93 |
| Optional PostgreSQL P30 and Redis P31, separate | 2 | 48 | 12 |

The first row has a median of 10 steps and 8 distinct IDs per scenario. Rank IDs
by frequency, breaking ties alphabetically. The first ten account for 569 of 889
occurrences and cover seven complete scenarios as written. These figures describe
the suite. They cannot tell us how often real teams use each step.

For the runtime reference, run `python3 scripts/run_payment.py` in a **separate clean
checkout of v0.5.0** with the [payment prerequisites](payments.md#run). We verified
75 HTTP scenarios across 76 executions, including the P01 replay. The runner
requires the [expected failures](../../spec/diagnostics.json) for P25 (missing fixture,
zero sends), P26 (wrong amount) and P27 (401 instead of 201, one send, token hidden).
A generic failure is insufficient. The [short lesson](learn-http.md#retry) is a later
teaching example. Its 13 steps omit some P10 checks and do not change this baseline.

<a id="tasks"></a>
## Give the same six tasks to both groups

Use only synthetic data. Prepare an isolated working copy per trial. Supply identical
configuration and fixtures, clear the target scenario's answer and keep the reference
with the facilitator. For diagnosis, supply the broken case instead. Change a single
service or mock behaviour at a time on a private test double or recorded input.
Keep the original suite intact. Verify the defect independently before scoring.

| Task and reference | Successful result | Defect the test must expose |
|---|---|---|
| Health · [3 steps](../../examples/http/features/health.feature) | GET returns 200 and the body matches UP. | Return 200 with DOWN. A status check alone misses it. |
| Payment · [P01](../../acceptance/features/authorization.feature) and [P16](../../acceptance/features/lifecycle.feature) | Authorize once, then retrieve the payment created in P16 by its captured ID. The scenarios have separate setup. | Return another valid payment ID on GET. Check the ID even if the body matches the template. |
| Diagnosis · [P27](../../acceptance/features/diagnostics.feature) | Identify the 401 and restore valid authorization for a 201. Never print a token. | Override the bearer value with an invalid synthetic token. Keep the expected status at 201. |
| Retry · [P10](../../acceptance/features/resilience.feature) | Two lookups in order, 503 then 200, same correlation and one bank call. | Change only the second lookup's correlation. Counts and final status still look right. |
| Duplicate · [P14](../../acceptance/features/notifications.feature) | Replay the same key, preserve the payment ID and verify exactly one notification through the full two-second window. | Deliver a second notification for the same payment with a new event ID 1.8 seconds after the replay response. An immediate count can miss it. |
| Stream · [P49](../../acceptance/features/streams.feature) | Observe PENDING before release, then PROCESSING and AUTHORIZED, with three ordered IDs and EOF. | Skip the middle event but keep the final status. Inspecting the same record twice must not advance it. |

For P14, start a separate observer before replay. Keep it active for at least two
seconds after the replay response even if the author's test finishes first. Score
the defect only if the observer confirms both deliveries for the same payment.

The sheet's `service_commit` records the suite's Playground pin. Health uses a local
server. The original [P27 receiver](../../acceptance/diagnostics_test.go) always returns
401 and cannot demonstrate a repair. For a repair trial, use a private copy of P01
against the isolated Playground. Insert P27's header table just before the POST and
set `INVALID_TOKEN` to a synthetic value different from the test token. Supply the
redacted observation “expected 201, received 401” to both groups. The v0.5.0 CLI
only identifies the failed step. Removing the override restores the configured
authorization. Leave the tagged P27 unchanged.

<a id="record"></a>
## Record and compare sessions

1. Copy the twelve `session` rows for each anonymous participant. Use a random local
   code, experience group, order, exact variant revision and service SHA. Alternate
   which version goes first. Keep the machine, time budget, starting state, allowed
   help and defect controls identical. Give the original group the tagged guides.
   Warm up dependencies before timing.
2. Start when the author receives the task. Record elapsed seconds to the first
   correct clean run in `first_pass_s`. From the first failed run to the first verified
   repair record `repair_s`. For P27 start with the mismatch. Count each deliberate
   documentation lookup and each edit followed by a rerun after an error. Record a
   timeout or abandoned task in `outcome`. Leave unobserved fields blank.
3. Count authored steps and distinct IDs as above. For P01 and P16 combine both
   scenarios and take the union of their IDs. Record nonblank feature and fixture
   lines separately, including tables, counting shared files once. Keep the six
   `corpus` rows unchanged.
4. Record 1 or 0 for clean success, defect detection for the intended reason and
   `false_pass` (1 if a known defect passed). An unrelated failure is inconclusive.
   Report completed and attempted samples per task, variant and experience group,
   median times and lookup counts, and mistaken passes over valid defect trials.
   Keep failed and missing observations visible. Compare effort only alongside coverage.
   Keep notes local and omit identities, raw requests and credentials.
