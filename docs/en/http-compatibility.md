<a id="overview"></a>
# Verify an upgrade from v0.5.0

The same 75 HTTP scenarios ran on both versions. The candidate also ran
the release features unchanged. This checks the reference suite. Run your
own features and custom registrations before upgrading. See the
[comparison matrix](http-equivalence.md) for substitutions that change a verdict,
a diagnostic or the time at which an assertion returns.

<a id="inputs"></a>
## Reproduce the comparison

| Input | Commit |
|---|---|
| StepPort Go v0.5.0 | [a35756e48c8e501871bedfdd561464ed7b9501c3](https://github.com/stepport/stepport-go/commit/a35756e48c8e501871bedfdd561464ed7b9501c3) |
| StepPort Go DX 04 | [7223bd615c27fd95bfb739a2255b8efc09bfb54a](https://github.com/stepport/stepport-go/commit/7223bd615c27fd95bfb739a2255b8efc09bfb54a) |
| Playground | [c1f05cdbd8203320068a0fecff029c21d0030c02](https://github.com/stepport/stepport-playground/commit/c1f05cdbd8203320068a0fecff029c21d0030c02) |

We used Ubuntu on WSL, Go 1.26.12 with race detection, Godog v0.16.0,
Python 3.12.3, Docker Compose v5.5.1 and WireMock 3.13.2-3.
From a full clone containing both commits and the review scripts, use
the [parser setup](author-baseline.md#release). Allow Docker to build
the pinned service and publish ephemeral loopback ports.

```sh
.venv/bin/python -B scripts/compare_http_authoring.py
python3 -B scripts/review_http.py
go test -race -count=1 ./...
```

Pass `../stepport-playground` to the [review script](../../scripts/review_http.py)
to fetch from a local clone. It extracts each StepPort commit into a
temporary directory, adds the same test file and verifies both contract
fixtures. Each revision runs the failed and repaired CLI commands on one
fresh stack. Each suite gets its own fresh stack. A separate
run checks all [three pilots](http-equivalence.md#pilots) on the candidate.
The last run uses the entire v0.5.0 feature directory with the candidate.
No working tree files are replaced.

In an earlier local run, P14, P15, P39 and P42 failed to send after Compose
recreated the service for notifications. The run stopped. A full rerun on
fresh stacks passed without changes. The cause remains undetermined.

The [independent Playground checks](https://github.com/stepport/stepport-playground/issues/50)
verified the same service revision, including rejection of missing retries
and switched correlations. Only documentation and standalone checks differed
from the regular pin at that time (`32356f1`).
The [Go workflow on DX 04](https://github.com/stepport/stepport-go/actions/runs/50634952388)
also exercised that revision. Run these suites separately on the
[current pin](../../scripts/run_payment.py), which includes report caching.
PostgreSQL and Redis scenarios are outside the HTTP comparison.

```sh
python3 -B scripts/run_payment.py
python3 -B scripts/run_payment.py --pilots
python3 -B scripts/run_postgresql.py
python3 -B scripts/run_redis.py
```

<a id="results"></a>
## Interpret the results

Each of the three HTTP runs accounted for P01–P29 and P32–P77.
There were **76 executions per run**, including a second P01 for isolation.
The [diagnostic contract](../../spec/diagnostics.json) requires three
intentional failures. The [receiver and report checks](../../acceptance/diagnostics_test.go)
reject the wrong cause, a cleanup error or leaked credentials.

| Case | Required outcome on both versions |
|---|---|
| P25 | Missing `requests/absent.json` at `httpclient.sendFile`. No request. |
| P26 | `httpclient.body` at `$.amount` expected 1251 and received 1250. |
| P27 | One POST to the rejecting receiver. `httpclient.status` expected 201 and received 401. |

To test a repair against the real service, the script puts P27's invalid
header override into a temporary P01 and then runs the original P01.
A loopback observer checks the actual bearer header and counts POSTs.
Each version failed once with 401 and passed once with 201, one POST per
run. Neither token appeared in CLI output. The release named the failing
step. Candidate `--details` also reported `mismatch` and both status codes.
This measures a known correction. [Time to find it](author-review.md#sessions)
remains unknown.

<a id="controls"></a>
## Try to make the checks miss a defect

The same [controlled cases](../../httpmock/author_control_test.go) ran on
each version. Six clean cases passed. The complete checks caught all five
injected defects below. Three deliberately weakened checks missed a defect
each. The counts cover application requests, excluding mock administration.

| Task | Independent input and traffic per run | What exposed the defect |
|---|---|---|
| Health | One GET, 200 with DOWN | Body fixture. Status alone passed. |
| P01 and P16 | One POST in P01. A POST then a GET with a different valid UUID in P16 | Saved ID comparison. The body template alone passed. |
| P10 | One POST, lookup replies 503 then 200, changed correlation on retry | Header comparison across both attempts despite a 201. |
| P14 | One delivery already recorded at replay, second event with the same body at 1.8 s | Exact count over 2 s. The immediate count passed. |
| P49 | POST, stream GET, release PUT. Event 3 arrived in place of event 2 | The release failed the combined step. The candidate read event 3 and failed its ID check despite the AUTHORIZED state. |

P14 isolates the observation after replay using `testing/synctest`.
An independent observer stays until two seconds even when the check returns
early. The live suite covers the full replay. The loopback cases substitute
provider evidence to control one defect at a time.

Also run the [paired inputs](http-equivalence.md#families) and the tests for
[wrong routes](../../httpmock/observation_test.go), [lost events and read retries](../../httpmock/wait_test.go),
[missing or ambiguous attempts](../../httpmock/attempt_test.go),
[byte and time violations](../../httpclient/equivalence_test.go) and
[wrong response selection](../../httpclient/history_test.go).
A retry of a journal read must never repeat a write. One snapshot cannot
prove what happens later. The [pilot comparisons](http-equivalence.md#pilots)
identify changes in read counts and partial writes.

<a id="consumers"></a>
## Check a consumer

Run in a clean copy of each StepPort revision.

```sh
go test -count=1 -race -run '^Test(Standalone|ExistingGodog|ValidationAndCatalogue|Preflight)$' . ./examples/core ./examples/http
go run ./cmd/stepport snippets
python3 -B scripts/check_consumer.py
```

The standalone and existing Godog suites, custom registration checks,
external module, default CLI text and JUnit checks passed. All 93 original
snippet keys kept their prefixes and bodies. Descriptions changed. The
candidate exports 99 default snippets. PostgreSQL and Redis stay opt-in.
Check for overlaps with the six additional phrases in your own suite.
This review cannot certify untested custom expressions or third-party
providers. See the [authoring decisions](http-decisions.md).
