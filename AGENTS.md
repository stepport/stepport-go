# StepPort Go

Build a modular Go library for reusable Godog component tests against services
in any language. Read the [English guide](docs/en/index.md) and its
[Portuguese counterpart](docs/pt-BR/index.md). Keep the Gherkin corpus
and portable matching examples aligned with public step changes.
Use the [payment guide](docs/en/payments.md) to trace features to Playground
dependencies and the [design proposal](docs/en/design.md) for API review.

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
- Use Go 1.26, Git and Python 3.12 from the repository root after staging
  new files and refreshing origin/main. Keep [the example](examples/core)
  runnable in both standalone and existing Godog suites without Docker.

```sh
gofmt -l .
go mod tidy -diff
go mod verify
go vet ./...
go build ./...
go test -race -cover ./...
go test ./examples/core -v
python3 -m venv .venv
.venv/bin/python -m pip install --only-binary=:all: --require-hashes -r scripts/requirements.txt
.venv/bin/python -B -m unittest discover -s scripts -p 'test_*.py'
.venv/bin/python -B scripts/check_scenarios.py
python3 scripts/check_docs.py --base origin/main
```

- Open or update the PR with `Closes #N`, checks and compatibility impact.
  Follow SemVer. Never push to main, merge, release or publish without explicit
  maintainer authorization. Use squash merges and delete merged branches.
- If interrupted, record completed work, tests, blockers and the next action
  on the existing issue or PR so another contributor can resume.
