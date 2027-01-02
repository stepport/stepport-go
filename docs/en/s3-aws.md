<a id="overview"></a>
# Review a one-time AWS S3 check

**Live evidence is pending.** [Issue #191](https://github.com/stepport/stepport-go/issues/191)
grants no AWS access or spending authority. The [local suite](s3.md#run)
checks signed requests, report contents, isolation and simulated failures.
It cannot prove AWS policy evaluation, regional TLS routing, session expiry,
conditional operations on AWS, billing or removal of persistent objects.

The [Playground writer](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/internal/payments/s3.go)
accepts only its local fixture and synthetic identity. The
[StepPort reader](../../internal/s3reader/reader.go) sends a bucket and key
without an expected owner. Never point the Compose profile at AWS.
A live attempt requires separately reviewed application and suite adapters
that enforce the controls below, including owner checks on **every** S3 call.
Until those exist and the owner approves a run, stop after the local checks.

<a id="offline"></a>
## Rehearse locally

From the repository root, run these checks without AWS credentials.

```sh
python3 -B scripts/check_s3_plan.py
python3 -B scripts/check_s3_plan.py --rehearse
python3 -B -m unittest discover -s scripts -p 'test_*s3*.py'
go test -count=1 -run '^Test(Registration|ScopedAbsence|ReaderFailureAndCleanup|SDKReaderConfig)$' ./internal/s3reader
```

The [checker](../../scripts/check_s3_plan.py) defaults to disabled.
Its only option rehearses the call counts and cleanup in memory with
synthetic records. Unsupported settings exit with code 2. The tests also
exercise invalid bindings, interruption, deadlines, changed objects and
redacted errors. The rehearsal has no AWS client. Passing it leaves all
live results pending.

<a id="approval"></a>
## Obtain approval for one run

- Record the approved account, bucket owner, private test bucket, one
  region, role ARNs, time window, cost ceiling and named cleanup owner
  in a restricted ticket. Require explicit approval for these exact
  inputs, the adapter revisions and the [budget](#budget). Keep the
  confirmation and credentials outside Git and CI.
- Have the owner verify an existing, dedicated general purpose bucket
  in that account and region. Require public access blocked, ACLs disabled,
  Standard storage with SSE-S3, versioning never enabled, no Object Lock,
  retention, legal holds or replication. Exclude requester pays, production
  data, public grants and bucket-wide changes. Stop if any condition is
  unknown or would need a change.
- Allocate a fresh, exclusive `runs/<id>/` prefix with 32 random lowercase
  hexadecimal digits. Keep other writers out. Have the owner identify an existing
  synthetic sentinel **outside** that prefix and supply its expected
  contents privately. Never write to it.
- Supply five distinct short-lived sessions valid through cleanup. Use
  regional HTTPS with certificate verification and an explicit destination.
  Disable ambient credential lookup, proxies, redirects, retries and SDK
  logging. Verify each session once with regional STS `GetCallerIdentity`
  against the account and expected role. Require `ExpectedBucketOwner`
  and the approved region on every S3 request. Stop on any mismatch.

<a id="roles"></a>
## Separate the permissions

| Session | Maximum scope |
|---|---|
| Application | Conditional `s3:PutObject` only under this run's `reports/`. |
| Probe | Conditional `s3:PutObject` only on this run's `control.json`. |
| Reader | `s3:GetObject` for the reports, control and exact sentinel. Require suitable `s3:ListBucket` permission for missing keys in this run. |
| Restricted reader | `s3:GetObject` on the control only, no list permission and no report access. |
| Cleanup | Conditional `s3:DeleteObject` and any `s3:GetObject` needed to match a specific ETag, only for confirmed creations in this run. |

Require `If-None-Match: *` on all [writes](https://docs.aws.amazon.com/AmazonS3/latest/userguide/conditional-writes.html). Review effective grants and
denies with the owner. Never enumerate objects. A prefix condition on a
listing grant alone cannot prove that a missing GET returns 404. If the
approved scope cannot support the required observation, record the gap
and stop without widening access.

<a id="budget"></a>
## Reserve requests and estimate cost

| Phase | Deadline | STS | PUT | GET | DELETE |
|---|---|---:|---:|---:|---:|
| Verification | 60 s | 5 | 5 | 9 | 0 |
| Independent cleanup | 30 s | 0 | 0 | 9 | 4 |

Reserve each attempt before dispatch, including expected failures.
Enforce both phase deadlines with a monotonic clock. Allow at most
500 ms per S3 call including transfer, subject to earlier deadlines.
Bound each request and response body to 64 KiB, including
errors. Close streams even on failure. The 32 attempts allow at most
4 MiB of body data in both directions combined, excluding headers and TLS.
Cap user metadata at 2 KiB per object and storage at four objects or
256 KiB. No multipart operations or extra polls against S3.

For illustration only, at USD 0.005 per thousand PUTs, 0.0004 per thousand
GETs and zero per DELETE, 27 S3 attempts cost USD 0.0000322. At USD 0.023
per GiB-month, a full month of 256 KiB adds about USD 0.00000562.
Before approval, replace those assumptions with [regional prices](https://aws.amazon.com/s3/pricing/)
and include STS, transfer, logging, taxes and any other charges. Reject
unknown costs or estimates above the approved total. Request limits
cannot guarantee a bill, especially if cleanup fails.

<a id="matrix"></a>
## Verify the approved scope

1. After the five identity checks, read the foreign sentinel once.
   At the missing control key, require the reader to see 404
   `NoSuchKey` and the restricted reader to see 403 `AccessDenied`.
   A denial never proves absence. Enable `ConfirmMissing` only in a
   verified scope. A generic 404 or `NoSuchBucket` is inconclusive.
2. Have the probe create its control once and attempt a different value
   at the same key. Expect 200 then 412 `PreconditionFailed`. Read once
   and verify that the original content and metadata survived.
3. Follow the [report matrix](s3.md#reports) with synthetic payments.
   Use each original 202 ID for its exact `reports/<id>.json` key
   under the approved run prefix.
   Before releasing the held report, verify one authorized `NoSuchKey`.
   Create the third payment while held and release once before six seconds.
   Expect one conditional write per report and HTTP counts 0, 2 and 3.
4. After each completion, [compare](s3.md#match) one complete GET with
   independently derived bytes, length, SHA-256, `application/json`,
   `report-version` and `report-id`. Never use ETag as a digest.
   The restricted reader must get 403 for one known existing report.
   Check request counts separately from final object state.

<a id="cleanup"></a>
## Stop safely and retain evidence

Stop new work on cancellation, timeout, exhausted allowance, unexpected
status, identity drift, throttling, changed content or uncertain ownership.
Quiesce workers. Never replay an unconfirmed write. Even on partial setup,
start the reserved cleanup window with an independent deadline.

Keep a private manifest of exact keys, successful creations and original
evidence. For each confirmed creation, the reader rechecks the current
content and metadata. Require the same opaque ETag before the cleanup role
issues one conditional [DeleteObject](https://docs.aws.amazon.com/AmazonS3/latest/API/API_DeleteObject.html)
with `If-Match`. The reader must then
confirm `NoSuchKey`. Finally, recheck the sentinel unchanged. Never delete
a bucket, a prefix, a neighbor or an uncertain object. If cleanup is unsafe
or incomplete, stop and escalate the outstanding keys privately to the
named owner. Require fresh authorization for additional calls.

Report only revisions, tool versions, pass or failure categories, counts,
bytes, timings, cost estimate and actual charges when known, cleanup status
and sentinel outcome. Omit identities, keys, URLs, payloads, headers,
tokens and raw logs. Keep simulated and AWS results separate in the
[readiness review](https://github.com/stepport/stepport-go/issues/192).
A pending or incomplete run leaves the AWS claims unverified.
