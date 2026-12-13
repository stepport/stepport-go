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

## Local checks

From the repository root with Go 1.26, Git, Python 3.12 and a current `origin/main`,
stage new files and run the same checks as CI.

```sh
gofmt -l .
go mod tidy -diff
go mod verify
go vet ./...
go build ./...
go test -race -cover ./...
python3 -m venv .venv
.venv/bin/python -m pip install --only-binary=:all: --require-hashes -r scripts/requirements.txt
.venv/bin/python -B -m unittest discover -s scripts -p 'test_*.py'
.venv/bin/python -B scripts/check_scenarios.py
python3 scripts/check_docs.py --base origin/main
```

The scenario check parses the [features](acceptance/features), compiles
Background steps and checks the [draft grammar](spec/steps.json). Keep each
scenario ID stable. Give each example one prerequisite tag and describe
intentional failures in [diagnostics](spec/diagnostics.json). This check
does not run a service or execute steps.

The documentation checker compares tracked changes from the common ancestor and validates
the current trees, section IDs, fenced blocks and local Markdown links.
Omit `--base` for a structural check without Git history. Neither mode checks
the meaning of translated prose.

For HTTP changes, also [run the payment tests](docs/en/payments.md#run).
The acceptance job builds the pinned Playground from source. Keep its
revision explicit and check the WireMock digest when updating it.
