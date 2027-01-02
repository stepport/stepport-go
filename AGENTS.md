# StepPort Go

Build a modular Go library for reusable Godog component tests against services
in any language. Read the [English guide](docs/en/index.md) and its
[Portuguese counterpart](docs/pt-BR/index.md). Verify the [HTTP quickstart](docs/en/getting-started.md)
in a separate consumer module before proposing a release. Keep the Gherkin corpus
and portable matching examples aligned with public step changes.
Use the [payment guide](docs/en/payments.md) to trace features to Playground
dependencies and the [grammar guide](docs/en/design.md) for API review.
Follow the [resource guide](docs/en/resources.md) for fixtures and templates.
Follow the [HTTP client guide](docs/en/http-client.md) for transport and history.
Follow the [HTTP mock guide](docs/en/http-mock.md) for routing and isolation.
Use the [assertion guide](docs/en/assertions.md) for comparisons, selectors and
[bounded observations](docs/en/assertions.md#wait).
Keep the portable resource, template, assertion, selector and timing cases in `spec/`
aligned with contract changes. Every published step example must occur
verbatim in a successful payment scenario.

- Keep one module `github.com/stepport/stepport-go`, package `stepport`, and
  a small public API. Prefer Go composition, explicit registration, standard
  packages and `internal/`. Support existing Godog suites and custom steps.
- Core must remain independent of providers, Docker, `httpclient` and
  `httpmock`. Start sequentially. Isolate scenario and extension state,
  clean up owned resources on failure and redact secrets. Avoid mutable globals.
- Treat Gherkin, `stepport.yaml`, `STEPPORT_`, fixtures and matching rules as
  contracts. Keep portable schemas and conformance cases in `spec/`, human
  guidance in docs. Test assertions with independent expectations.
- Keep acceptance tests here. Pin a release or local build commit of the
  independent [Playground](https://github.com/stepport/stepport-playground).
  Never depend on an unversioned image.

## Before each task

1. Read this file and [CONTRIBUTING.md](CONTRIBUTING.md). Check the remote,
   `git status -sb`, `git branch -avv`, recent commits and existing changes.
2. Check open PRs, GitHub Issues and the active milestone here. Follow linked
   dependencies across repositories. Resume work in progress first, then
   select the next unblocked issue. Check for duplicates before creating
   anything. Keep backlog and handoffs on GitHub.
3. Preserve others' edits. Use a focused GitHub Flow branch off current
   `main`, Conventional Commits and English for all technical work.

## Before handoff

- Update affected contracts, tests and examples. Mirror paths and meaning
  across both docs trees in the same PR. Explicitly review translations.
- Use the latest Go 1.26 patch, Git and Python 3.12 from the root after staging
  new files and refreshing origin/main. Keep [the example](examples/core)
  runnable in both standalone and existing Godog suites without Docker.
- For HTTP changes, run `python3 scripts/run_payment.py` with Docker Compose v2
  or use the [external service instructions](docs/en/payments.md#run).
  Run the notification overlay only for `@needs-notifications`. Keep writes outside
  observation loops and exercise timing contracts with `testing/synctest`.
- For [PostgreSQL](docs/en/postgresql.md) changes, also run
  `python3 -B scripts/run_postgresql.py`. Keep the optional Go extension
  separate from the built-in HTTP catalogue and the HTTP-only stack.
- For [Redis](docs/en/redis.md) changes, run `python3 -B scripts/run_redis.py`
  separately. Keep the read-only assertion opt-in and test against an
  isolated primary with disposable credentials.
- For [S3](docs/en/s3.md#run) changes, run `python3 -B scripts/run_s3.py`
  twice. Verify the exact key with an independent reader. Require an
  authorized `NoSuchKey` response to confirm absence.

```sh
gofmt -l .
go mod tidy -diff
go mod verify
go vet ./...
go build ./...
go test -race -shuffle=on -cover ./...
go test -count=1 -v ./examples/core ./examples/http
python3 -m venv .venv
.venv/bin/python -m pip install --only-binary=:all: --require-hashes -r scripts/requirements.txt
.venv/bin/python -B -m unittest discover -s scripts -p 'test_*.py'
.venv/bin/python -B scripts/check_scenarios.py
python3 scripts/check_docs.py --base origin/main
```

- Follow [CONTRIBUTING.md](CONTRIBUTING.md) for the pinned lint,
  vulnerability and fuzz checks and the release candidate checklist.
- Open or update the PR with `Closes #N`, checks and compatibility impact.
  Follow SemVer. Use squash merges and delete merged branches.
- The maintainer authorizes agents to review and merge dependency-only PRs
  opened by GitHub Dependabot (`dependabot[bot]`, user ID `49699333`) from
  this repository into `main`. Check the full diff, compatibility, pins and
  security. Require passing CI on the reviewed head, recheck after updates,
  merge that exact SHA and verify CI on main. Leave risky changes open.
- Never bypass branch rules. Direct pushes to main, other merges, releases
  and publication require separate explicit maintainer authorization.
- If interrupted, record completed work, tests, blockers and the next action
  on the existing issue or PR so another contributor can resume.
