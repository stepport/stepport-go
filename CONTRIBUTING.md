# Contributing

Search GitHub Issues, milestones and open pull requests first. Continue existing
work where possible. Agree on one verifiable outcome and link its dependencies.
Use English for code, identifiers, filenames, examples and GitHub discussions.

Branch from current `main` with a focused name such as `docs/getting-started`.
Use Conventional Commits and a matching PR title. Include `Closes #N`, test
results and any compatibility effects. Keep secrets out of fixtures and reports.
Maintainers use Squash and Merge and remove merged branches. Releases follow
Semantic Versioning.

## Documentation

Update `docs/en/` and `docs/pt-BR/` together, including moves and deletions.
Use identical English paths, heading levels and fenced examples. Put a stable
anchor such as `<a id="overview"></a>` on its own line immediately before
each Markdown heading starting with `#`. Use relative Markdown links and link to
explicit IDs. Keep examples in English. Read both versions for equivalent
meaning before checking the translation box in the PR.

## Maintain the HTTP step index

Assign each built-in ID to one family in [the task map](spec/step-families.json).
Keep the four learning levels and family anchors in order in the [English](docs/en/steps.md)
and [Brazilian Portuguese](docs/pt-BR/steps.md) guides. Write the explanations
outside the marked tables. Translate the registered usage in
[`portuguesePurposes`](cmd/stepport/steps_pt_test.go).

Refresh both tables from the repository root. The test matches each editor
example and its full argument to a successful payment scenario before writing.

```sh
go test ./cmd/stepport -run TestSnippetPaymentExamples -args -update-step-index
```

Review the diff and run the ordinary checks below. Without the update flag
the Go test checks the committed index offline. The documentation checker
also verifies internal links and section IDs.

## Local checks

Use the latest Go 1.26 patch, Git, Python 3.12 and golangci-lint v2.16.0. Refresh
`origin/main`, stage new files and run these checks from the repository root.
The vulnerability check needs access to the Go vulnerability database.

```sh
gofmt -l .
go mod tidy -diff
go mod verify
go vet ./...
go build ./...
go test -race -shuffle=on -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
python3 scripts/check_consumer.py
golangci-lint run --build-tags=acceptance ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 -test -tags=acceptance ./...
python3 scripts/run_fuzz.py
python3 -m venv .venv
.venv/bin/python -m pip install --only-binary=:all: --require-hashes -r scripts/requirements.txt
.venv/bin/python -B -m unittest discover -s scripts -p 'test_*.py'
.venv/bin/python -B scripts/check_scenarios.py
python3 scripts/check_docs.py --base origin/main
```

The consumer check installs the CLI from the checkout and uses a local
module replacement in a temporary project with `GOWORK=off`, just as CI does.
It tests both Go integrations and checks CLI output and request counts
against a loopback health server. It checks offline catalogues before installing
optional extensions, verifies the HTTP and CLI dependency graphs, then tests
PostgreSQL, Redis, RabbitMQ and S3 registration and step matching from that module.
It also checks that the core, HTTP example and installed CLI do not link
the AWS SDK used by the [optional S3 extension](docs/en/s3.md#bindings).
These checks need no Docker, database or broker.

The fuzz runner discovers each Go target and runs it for five seconds with
one worker. Commit minimised failures as regression cases after removing
sensitive data. Normal Go tests also run the saved inputs.

The scenario check parses the [features](acceptance/features), compiles
Background steps and checks the [grammar](spec/steps.json). Keep each
[scenario ID](docs/en/design.md#scenario-ids) stable and unique across
all suites. Use `@P01` through `@P99`, then `@P100` and higher without padding.
Give each scenario one `@needs-…` prerequisite and describe intentional
failures in [diagnostics](spec/diagnostics.json). This check does not run
a service or execute steps.

The documentation checker compares tracked changes from the common ancestor and validates
the current trees, section IDs, fenced blocks and local Markdown links.
Omit `--base` for a structural check without Git history. Neither mode checks
the meaning of translated prose.

For HTTP changes, also [run the payment tests](docs/en/payments.md#run).
The acceptance job builds the pinned Playground from source. Keep its
revision explicit and check the WireMock digest when updating it.

For PostgreSQL changes, run `python3 -B scripts/run_postgresql.py` separately.
It builds the same revision and its pinned PostgreSQL fixture in a disposable
Compose project. [P30](docs/en/postgresql.md#run) uses the optional grammar
in [spec/postgresql.json](spec/postgresql.json). Keep the built-in CLI and
the HTTP payment runner independent of the database.

For Redis changes, run `python3 -B scripts/run_redis.py` separately.
[P31](docs/en/redis.md#run) uses the optional [Redis grammar](spec/redis.json)
and a disposable primary. Keep fixture writes outside the read-only step.

For [RabbitMQ](docs/en/rabbitmq.md#run) changes, run
`python3 -B scripts/run_rabbitmq.py` twice. Keep the [RabbitMQ grammar](spec/rabbitmq.json)
aligned with P86–P98, independent routing checks and worker failure controls.
Use the same pinned Playground revision for all acceptance suites. Each run
includes the [warehouse trials](docs/en/rabbitmq-adoption.md#live) in a fresh
consumer module. Use `python3 -B scripts/run_warehouse.py` for just that part.
For the [compatibility review](docs/en/rabbitmq-compatibility.md), use a clone
with the v0.7.0 tag and run `python3 -B scripts/compare_messaging.py`.

For [S3](docs/en/s3.md#run) changes, run `python3 -B scripts/run_s3.py`
twice. Keep the [S3 grammar](spec/s3.json) aligned with P99–P105. Use a
fresh prefix and disposable identities for each project. Run P105 in a
separate project so P102's payments cannot affect the submitted count.
Check [object comparisons](docs/en/s3.md#match)
against one response and validate the same local fixtures with the offline CLI.
Exercise the [S3 wait cases](spec/s3-waits.json) with `testing/synctest`.
Verify that only confirmed absence can trigger another read. Keep writes
and HTTP polling outside the S3 wait. Test [capture](spec/s3-captures.json)
after independent deletion and confirm that the extension makes no extra read.
Keep [write failures and recovery](docs/en/s3.md#recovery) in private
acceptance tests. Require independent evidence for each failed key and
the next healthy job. Check both concurrent projects, partial setup,
cleanup, progress and JUnit diagnostics without forwarding raw output.
Run `python3 -B scripts/run_inventory.py` for the [independent CSV consumer](docs/en/s3-adoption.md).
Keep the inventory application in a separate process and compare both readers
with the same permissions and deadlines.
When the shared Playground pin changes, rerun all suites.
For the [S3 compatibility review](docs/en/s3-compatibility.md), use a full clone
with the v0.8.0 tag and run `python3 -B scripts/compare_s3.py`.

## Check a release candidate

1. Review changes to the [public contracts](docs/en/index.md#compatibility).
   Follow SemVer and describe incompatible changes and migration steps, including
   pre-v1 changes. Keep the Playground version independent.
2. On the candidate commit, run all local checks,
   `go test -count=1 -v ./examples/core ./examples/http`
   and `python3 scripts/run_payment.py`. Run `python3 -B scripts/run_postgresql.py`
   for P30 and `python3 -B scripts/run_redis.py` for P31 in separate stacks.
   Confirm the standalone and existing Godog suites
   both run. Check expected failures, isolation and coverage.
3. Once the candidate commit is available on GitHub, follow the
   [quickstart](docs/en/getting-started.md#consumer). From that checkout,
   run `python3 scripts/check_consumer.py --revision "$(git rev-parse HEAD)"`
   to test the remote install without a replacement. This compares the CLI
   and library module versions and checksums. Record the full SHA, toolchain,
   Playground pin, checks, limitations and any blockers in the PR.
   Obtain explicit maintainer approval before tagging or publishing.
