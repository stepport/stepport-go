<a id="overview"></a>
# StepPort Go v0.9.0 release notes

The API says a report is complete. Can a separate client read it at the
promised key? Does it contain the payments that existed when you requested
it? StepPort Go v0.9.0 adds **five optional, read-only S3 steps** to answer
these questions through the same API a consumer would use.

[Install the CLI and library](getting-started.md#consumer) from the
[v0.9.0 tag](https://github.com/stepport/stepport-go/releases/tag/v0.9.0).
Use the same tag for the example and optional extensions. In an existing
Go module, run `go install github.com/stepport/stepport-go/cmd/stepport@v0.9.0`
and `go get github.com/stepport/stepport-go@v0.9.0`.

See [#210](https://github.com/stepport/stepport-go/issues/210) for the release checks.
The [compatibility review](s3-compatibility.md) supports isolated Go trials.
**Live AWS validation is pending.**

<a id="changes"></a>
## What changed since v0.8.0

| Phase | What to try |
|---|---|
| 1. Contract and isolation | [Bind a name to one key](s3.md#bindings) under a fresh prefix. Derive it from the submission ID. Keep the bucket, endpoint and permissions in Go. |
| 2. Publication | [P99–P101](s3.md#run) check presence, absence before release and absence after publication fails. A denied read leaves the outcome unknown. |
| 3. Integrity | [Compare body and metadata](s3.md#match) in one response. P102 checks the payment count. Use an independent fixture for length and SHA-256. Treat the ETag as opaque. |
| 4. Delayed reports and recovery | [P103–P105](s3.md#delayed) cover bounded reads, reuse of verified fields and the snapshot at submission. Check [rejected writes, conflicts and lost acknowledgements](s3.md#recovery) before repeating an action. |
| 5. Authoring and adoption | [Find the steps](steps.md#objects), [export snippets](snippets.md#objects) and [check features](check.md#objects) offline. Check an [inventory CSV export](s3-adoption.md) in a second application and compare results with a direct SDK client. |

<a id="steps"></a>
## Choose the evidence to collect

| Step ID | What it establishes |
|---|---|
| `s3.present` | The reader retrieved the complete object within the configured limits. |
| `s3.absent` | An authorized read returned `NoSuchKey` at that instant. |
| `s3.match` | A single response matched the local expectation. |
| `s3.waitMatch` | The first complete response matched before the deadline. Only confirmed absence allows another attempt. |
| `s3.capture` | The verified response supplied one non-null field without another GET. |

In [P104](../../acceptance/s3/features/reports.feature), HTTP has already
returned the submission ID and reported completion. Read the object once.
Use the ID from its body to look up the report. Compare the result with
the original ID and the value from object metadata.

```gherkin
    And the S3 object "report" should match "report.json"
    And I save the S3 object "report" field "$.body.id" as "objectReportId"
    And I save the S3 object "report" field "$.metadata['report-id']" as "metadataReportId"
    When I send an HTTP request to "GET /reports/${objectReportId}"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${reportId}"
    And the HTTP response field "$.id" should equal "${metadataReportId}"
```

Register [`s3.New`](s3.md#bindings) once with an explicit reader, prefix,
byte limit and named bindings. Enable `ConfirmMissing` only after
[verifying access for missing keys](s3.md#evidence). The reader allows
up to 64 KiB and 500 ms per GET. A [wait](s3.md#wait) allows at most eight
attempts in up to three seconds. A mismatch, denial, incomplete response
or cancellation ends the wait. Keep writes outside the loop.

<a id="preview"></a>
## Check all 30 optional scenarios without Docker

After the [POSIX quickstart](getting-started.md#consumer), keep the same
shell with `repo`, `consumer` and `revision` set. Leave `STEPPORT_` overrides
unset. The loopback settings satisfy the HTTP configuration. These commands
make no service requests and require no cloud credentials.

```sh
(
  set -e
  cd "$repo"
  preview=$(mktemp -d)
  git archive "$revision" acceptance | tar -xf - -C "$preview"
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  cli="$consumer/bin/stepport"
  "$cli" steps --catalogue s3 --family objects
  "$cli" steps --catalogue s3 --id s3.waitMatch
  "$cli" snippets --catalogue s3,rabbitmq,redis,postgresql --guided > "$preview/optional.code-snippets"
  for owner in redis postgresql rabbitmq s3
  do
    cd "$preview/acceptance/$owner"
    "$cli" check --catalogue "$owner" --strict features
  done
)
```

Expect six Redis scenarios (173 steps), four PostgreSQL scenarios (98 steps),
13 RabbitMQ scenarios (382 steps) and seven S3 scenarios (168 steps).
The guided export has 123 entries, including two feature starters.
A `deferred:` warning keeps exit code zero on a successful check. Verify
registration, permissions and external effects in Go.

Run [HTTP](payments.md#run), [PostgreSQL](postgresql.md#run),
[Redis](redis.md#run), [RabbitMQ](rabbitmq.md#run) and [S3](s3.md#run) in
separate profiles on the same [Playground revision](https://github.com/stepport/stepport-playground/commit/b55818ba2bd4fd8704023e6671e9e5bac90f88ea).
The 75 HTTP scenarios plus the 30 optional ones cover P01–P105. The HTTP
suite also replays P01. Playground is versioned independently.

<a id="compatibility"></a>
## Upgrade from v0.8.0

- Keep the existing Go APIs, Godog v0.16.0 integrations, configuration,
  99 built-ins, 12 storage forms and five RabbitMQ forms. Default snippets
  and execution stay unchanged. `stepport run` executes built-ins only.
  The help now lists S3 for offline authoring.
- The module adds AWS SDK for Go v2 and Smithy dependencies, including
  the S3 client v1.119.4. The core, CLI and HTTP example do not link the SDK.
  Tools can read [`spec.S3Catalogue()`](../../spec/s3.go), the
  [grammar](../../spec/s3.json) and [optional catalogues](../../spec/optional-catalogues.json).
- For [negative cases](s3-adoption.md#troubleshooting), check the exit code
  and individual JUnit failures. Godog can report a passed status alongside
  a failure in a long scenario.
- The local writer accepts only its fixture. The reader does not send
  `ExpectedBucketOwner`. The [offline rehearsal](s3-aws.md#offline) cannot
  establish AWS policy decisions, billing or cleanup of persistent objects.
  Require [reviewed adapters and explicit approval](s3-aws.md#approval)
  before any live AWS run.

<a id="rollback"></a>
## Return to v0.8.0

Restore the previous features, fixtures, registrations, module files,
scripts and snippets. Remove S3 imports, bindings, local replacements
and catalogue selection. Rehearse the rollback in the temporary HTTP
module from the quickstart.

```sh
cd "$consumer"
revision=v0.8.0
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$consumer/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check
```

Both the CLI and library should report `v0.8.0`. Expect both Go tests to
pass and the CLI to print `Checked 1 scenario, 3 steps.` A version change
leaves application data in place. Clean up only the objects owned by the
test using the [separate cleanup role](s3.md#safety).
