<a id="overview"></a>
# StepPort Go v0.7.0 release notes (draft)

A payment can return 201 twice and still leave two creation rows. A report
can show the right ID and the wrong count. The v0.7.0 candidate adds **ten
optional steps** to check what the service stored and reuse verified data
in HTTP requests. The 99 built-in steps and two existing replay checks remain.

[Install the candidate](getting-started.md#consumer) from [commit 6fec443](https://github.com/stepport/stepport-go/commit/6fec44300d143cf4b041418f2c3e78543673fa43).
The latest published version is [v0.6.0](https://github.com/stepport/stepport-go/releases/tag/v0.6.0).
Follow [#149](https://github.com/stepport/stepport-go/issues/149) for release checks.

<a id="changes"></a>
## What changed since v0.6.0

| Phase | What to try |
|---|---|
| 1. Contracts | The [shared examples](persistence.md#examples) distinguish a missing record from an unavailable reader. The portable catalogues now cover multiple forms per extension. |
| 2. Redis | [P78–P81](redis.md#records) check absence, JSON content and the original absolute expiry. Named records also support text. A later read must not renew the deadline. |
| 3. PostgreSQL | [P82–P83](postgresql.md#rows) compare complete results, including empty sets, duplicate counts and typed values. A count alone would miss a second approval in place of a decline. |
| 4. Wait and capture | [P84](redis.md#wait) checks the count at submission even after a third payment. [P85](postgresql.md#wait) reads the committed payment ID and uses it in a GET. Only the read repeats. |
| 5. Authoring | [Find a step](steps.md#storage), [export editor snippets](snippets.md#storage) and [check a feature](check.md#storage) without installing readers. The [adoption guide](persistence-adoption.md) traces two deliberate failures and uses an inventory example with its own keys. |

<a id="steps"></a>
## Choose a storage step

| Task | Redis | PostgreSQL |
|---|---|---|
| Keep the v0.6.0 checks | `redis.record` (P31) | `postgresql.row` (P30) |
| Check now | `redis.absent`, `redis.present`, `redis.match` | `postgresql.rows` |
| Wait within a deadline | `redis.waitAbsent`, `redis.waitPresent`, `redis.waitMatch` | `postgresql.wait` |
| Save one field without another read | `redis.capture` | `postgresql.capture` |

In [P85](../../acceptance/postgresql/features/wait.feature), the registered
query must match the complete fixture before the scenario can save the ID.

```gherkin
    And the PostgreSQL query "paymentHistory" should return rows using "postgresql/first.json" within "3s"
    And I save the PostgreSQL result "paymentHistory" field "$[0].id" as "storedPaymentId"
```

Only a pending difference allows another attempt. A read error, invalid
fixture or cancellation stops the wait. A capture uses the last successful
snapshot in this scenario. A new read by the same extension invalidates it,
even if that read fails. [Repeated observations](persistence.md#observations)
cannot rule out a transient write between reads.

<a id="preview"></a>
## Check all ten storage scenarios without Docker

After the [POSIX quickstart](getting-started.md#consumer), return to the
repository root in the same shell. Keep `consumer` and `revision` set to the
temporary module and candidate commit. Start without `STEPPORT_` overrides.
The loopback settings satisfy the HTTP configuration. No requests are sent.

```sh
(
  set -e
  preview=$(mktemp -d)
  git archive "$revision" acceptance | tar -xf - -C "$preview"
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  cli="$consumer/bin/stepport"
  "$cli" steps --catalogue redis --id redis.waitMatch
  "$cli" steps --catalogue postgresql --id postgresql.rows
  "$cli" snippets --catalogue redis,postgresql --guided > "$preview/storage.code-snippets"
  for store in redis postgresql
  do
    cd "$preview/acceptance/$store"
    "$cli" check --catalogue "$store" --strict features
  done
)
```

Expect `Checked 6 scenarios, 173 steps.` for Redis and
`Checked 4 scenarios, 98 steps.` for PostgreSQL. Both catalogues together
offer eight Redis and four PostgreSQL forms alongside the 99 built-ins.
The guided export includes two starters for a total of 113 entries.

Both check modes inspect storage fixtures. Add `--strict` for HTTP fixture
checks. A `deferred:` warning on stderr leaves the success exit code unchanged.
Only the registered Go suite can verify bindings, permissions, actual data
and timing. `stepport run` accepts built-in steps only.

Run the [HTTP](payments.md#run), [Redis](redis.md#run) and
[PostgreSQL](postgresql.md#run) suites separately. They use the same
[Playground revision](https://github.com/stepport/stepport-playground/commit/9d4d583e93f9f7fd89a4c0ce052b2c3bf71eed8c)
and WireMock 3.13.2-3. The HTTP suite covers 75 scenarios plus one P01 replay.

<a id="compatibility"></a>
## Upgrade from v0.6.0

- Use Go 1.26.12 or a newer 1.26 patch. Keep the CLI, library and extensions
  on one revision. Godog v0.16.0, module dependencies, existing fixtures
  and the default HTTP catalogue are unchanged. The CLI and HTTP consumer
  still run without storage drivers. Check new patterns for conflicts with
  custom steps in [existing Godog suites](core.md#existing).
- Keep `redis.New` and `postgresql.New` for the original checks. Register
  each provider once. To combine old and new checks, pass `Reader.Replay`
  to [`redis.NewRecords`](redis.md#records) or `Reader.Queries` to
  [`postgresql.NewResults`](postgresql.md#rows). Let Go own the key scope,
  credentials and parameterized SELECTs. Grant the named Redis reader
  `GETRANGE` for bounded reads. The original replay reader uses `GET`.
- [PostgreSQL result columns](postgresql.md#types) now support booleans,
  exact decimals, dates, timestamps with time zone, JSON and JSONB.
  Declare nullable columns explicitly. SQL NULL and JSON null differ.
  Bindings still accept only UUID, BigInt and Text. Text must be valid UTF-8
  without NUL. The reader enforces read-only mode and its timeout even
  with mixed-case connection settings. Late reads and cleanup errors can
  fail a check.
- Extension authors can use [`(*Scenario).PrepareFixture`](../../assertion.go)
  to resolve one expectation for repeated comparisons. Tools can read
  [`spec.StorageCatalogue`](../../spec/storage.go) with `redis` or
  `postgresql`. Strict JSON consumers should accept the optional
  [`additionalSteps`](design.md#optional-grammar) array, keep the original
  `step` once and match cases by ID.

<a id="rollback"></a>
## Return to v0.6.0

Restore your original features, fixtures, registrations, scripts and editor
settings together. Remove the new API calls and `--catalogue`. To rehearse
the rollback in the temporary quickstart module, run the following.

```sh
cd "$consumer"
revision=v0.6.0
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$consumer/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check
```

The CLI and module should both report `v0.6.0`. Expect both Go tests to
pass and the CLI to print `Checked 1 scenario, 3 steps.`
Restore the saved module files in your own project. Rolling back the
framework leaves service data intact.
