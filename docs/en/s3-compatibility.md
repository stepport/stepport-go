<a id="overview"></a>
# S3 compatibility with StepPort Go v0.8.0

**Ready for an isolated trial in Go.** Submit work through the public API
and check the exact object through an independent read-only S3 client.
The application stays a black box. Keep existing HTTP, storage and RabbitMQ
suites on their current profiles. **Live AWS validation is pending.**
The [local results](#results) cover two applications and simulated storage.

<a id="inputs"></a>
## Reproduce the review

- Compare the [v0.8.0 tag](https://github.com/stepport/stepport-go/releases/tag/v0.8.0)
  at `ac6d7b00827a34b67d1fcc9b6ce4cee2dc206518` with the checkout.
  [Issue #192](https://github.com/stepport/stepport-go/issues/192) records the
  tested revision, workflow runs and checks on top of [the verified base](https://github.com/stepport/stepport-go/commit/23a510511af7f0b9c365524f9b3c5fdd08c9f52e/checks).
- All five acceptance runners use [one revision](../../scripts/run_payment.py)
  of Playground, [`b55818ba2bd4fd8704023e6671e9e5bac90f88ea`](https://github.com/stepport/stepport-playground/commit/b55818ba2bd4fd8704023e6671e9e5bac90f88ea).
  Check the [service CI](https://github.com/stepport/stepport-playground/actions/runs/53180529872)
  and [recompute the fixture input hash](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/en/s3-run.md#compatibility).
  SHA-256 of the build inputs is `0f4958b42828d214b526ed2ef535ef578b677415c61ff6d8efbd921c672a3bce`.
  The builder is `golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280`.
  Payment mocks use `wiremock/wiremock:3.13.2-3@sha256:0d4ecb3e4dc8213fd7a4d37d6a78f6e6b553a6d2e15bd51b0999781282ac61b3`.
- Local tools included Go 1.26.12, Git 2.56.1, Python 3.12.14, Docker Engine
  29.9.2, Compose 2.40.3, golangci-lint 2.16.0 and govulncheck v1.11.0.
  The suites used Godog v0.16.0 and the AWS SDK for Go v2 S3 client v1.119.4.

Use a full clone with the tag and the [contributor tools](../../CONTRIBUTING.md).
Start at the repository root without AWS credentials. The first four commands
need no Docker. Builds may download dependencies. The remaining commands
create disposable Compose projects. To use a local Playground clone, append
its path to each of those commands. The runner still checks out the pinned commit.

```sh
python3 -B scripts/compare_s3.py
python3 -B scripts/check_consumer.py
python3 -B scripts/run_inventory.py
python3 -B scripts/check_s3_plan.py --rehearse
python3 -B scripts/run_payment.py
python3 -B scripts/run_payment.py --pilots
python3 -B scripts/run_postgresql.py
python3 -B scripts/run_redis.py
python3 -B scripts/run_rabbitmq.py
python3 -B scripts/run_rabbitmq.py
python3 -B scripts/run_s3.py
python3 -B scripts/run_s3.py
```

<a id="compare"></a>
## What changes for an existing suite?

The [comparison](../../scripts/compare_s3.py) checks the tag before building,
compares the earlier contracts, examples, fixtures, configurations and P01–P98,
then checks 52 results. The six existing runtime packages keep their public
APIs. The spec package adds `S3Catalogue()`. CLI help adds S3 to the offline
catalogue hint. Both standalone and existing Godog examples pass.
Each revision makes 11 loopback health requests during execution and none
during offline checks.

The 99 built-ins, 12 storage forms and five RabbitMQ forms retain the same
step lists and both snippet formats across all eight earlier selections.
Strict checks, configuration overrides, exit codes, text and JUnit agree
on the tested paths. The XML comparison ignores only elapsed time.
The five new forms bring the full selection to 121 steps and 123 guided
snippets. Use `--catalogue s3` for offline authoring. `stepport run` still
executes built-ins only.

The module adds three direct and eight indirect AWS SDK and Smithy dependencies.
Earlier versions and the compiled CLI dependency list are unchanged.
The [clean consumer](../../scripts/check_consumer.py) checks that core, the HTTP
example and the installed CLI do not link the AWS SDK.

<a id="results"></a>
## Read the local evidence

Both [S3 runs](s3.md#run) took 69 s including checkout, interrupted startup
and cleanup. Each covered seven scenarios (P99–P105, 168 steps) plus controls,
for 41 case executions across four full projects. The runner checks aggregate
attempts against the per-case traces and the fixture's write counters.

| Group | Cases per run | Reader GETs per run | Writer PUTs per run | Run 1 | Run 2 |
|---|---:|---:|---:|---:|---:|
| P99–P104 and controls | 27 | 35 | 5 | 18.28 s | 17.16 s |
| P105 and controls | 6 | 19 | 2 | 20.35 s | 20.24 s |
| Two concurrent fault projects | 8 | 32 | 12 | 26.39 s | 27.63 s |

Each run recorded **86 GET attempts**, including one injected transport
failure before dispatch, and **19 application PUT attempts**, including
rejections. This excludes setup, independent probes and cleanup.
P103 and P105 can each take one to eight attempts, so the total can vary
from 84 to 98. P104 reused the verified response for two captures after
independent deletion. Denial, incomplete responses and mismatches failed
the read. Only [confirmed absence](s3.md#wait) allowed another attempt.
The [fault checks](s3.md#recovery) distinguished a rejected write, a collision
and a lost acknowledgement, then verified recovery, isolation and cleanup.
Diagnostics exposed counts without forwarding raw SDK output.

[Playground's own checks](https://github.com/stepport/stepport-playground/issues/82)
took 38.44 s and 37.27 s locally. They counted 15 authenticated writer attempts
per project in two projects per run. They exercise a different workload.
The independent [inventory export](s3-adoption.md#comparison) passed 13 cases
in each of two concurrent scopes in 5.3 s overall. Each scope made 13 submissions,
13 writes, 16 reads and three public lookups. The Godog and direct SDK paths
detected the same corruptions and access failures.

The same Playground revision also passed 75 HTTP scenarios in 76 executions
with P01 replay. Only P14, P15, P39 and P42 used the notification overlay.
P25 failed strict validation as designed. P26 and P27 failed only at runtime.
The three pilots stayed separate. Four PostgreSQL and six Redis scenarios
passed. Both RabbitMQ runs covered P86–P98 and the [warehouse trials](rabbitmq-adoption.md#comparison)
with 14 cases in each of two concurrent scopes. See [#192](https://github.com/stepport/stepport-go/issues/192)
for the times. Build caches and scheduling affect these measurements.

<a id="migration"></a>
## Try one read and roll back

1. Keep a copy of the pre-trial module files, fixtures, features and snippets.
   [Install the CLI and library at v0.9.0](getting-started.md#consumer) or
   build both from the same [checkout](s3-adoption.md#install) for the sample.
   The v0.8.0 release predates S3.
2. Register [`s3.New`](s3.md#bindings) once. Use an explicit region, local
   endpoint, synthetic reader credentials, a fresh prefix and a byte limit.
   Bind one key to the HTTP submission ID. Enable `ConfirmMissing` only
   after [verifying authorized `NoSuchKey` responses](s3.md#evidence).
3. Compare the body and metadata against independent expectations.
   [Capture a verified value](s3.md#capture) for another public HTTP read.
   Keep writes outside the wait. Check the exit code, progress and JUnit
   failure elements. In longer cases [Godog v0.16.0](s3-adoption.md#troubleshooting)
   can report a passed status alongside a failure. End negative controls
   at the failing step. [This limitation predates S3](rabbitmq-adoption.md#troubleshoot).
4. To roll back, remove the registration and any local module replacement.
   Restore the saved files, CLI and library at v0.8.0 together and rerun
   the [HTTP check after rollback](release-notes.md#rollback). Retain a direct SDK
   check if the export still needs coverage.

<a id="limits"></a>
## What remains unverified?

The [offline rehearsal](s3-aws.md#budget) counted five STS calls, five PUTs,
18 GETs and four DELETEs with a 4 MiB body budget and separate 60 s verification
and 30 s cleanup limits. It made zero AWS calls. Regional TLS, IAM decisions,
session expiry, conditional operations, billing and persistent cleanup remain
unverified. The Playground writer accepts only its fixture. The reader lacks
`ExpectedBucketOwner`. Require [reviewed adapters and explicit approval](s3-aws.md#approval)
for the account, scope, cost and cleanup before any live run.
See the [v0.9.0 release notes](release-notes.md) and the
[roadmap](https://github.com/stepport/stepport-go/issues/16) for the next cycle.
