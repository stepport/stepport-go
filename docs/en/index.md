<a id="overview"></a>
# StepPort Go

StepPort Go runs Gherkin component tests with Godog. Try the
[core guide](core.md) with Go 1.26. The example includes a typed extension
and an existing Godog suite. No Docker environment is required.

<a id="design"></a>
## Review the HTTP design

The [payment scenarios](payments.md) and [HTTP proposal](design.md)
describe the intended extensions. HTTP client and mock steps are still
under design. The Go tests check their grammar using test doubles.

<a id="checks"></a>
## Check a contribution

Use Go 1.26, Git and Python 3.12. From the repository root on Linux or macOS,
refresh `origin/main`, stage new files and run the following commands.
The Python environment is only needed for the design checks.

```sh
go vet ./...
go test -race -cover ./...
python3 -m venv .venv
.venv/bin/python -m pip install --only-binary=:all: --require-hashes -r scripts/requirements.txt
.venv/bin/python -B -m unittest discover -s scripts -p 'test_*.py'
.venv/bin/python -B scripts/check_scenarios.py
python3 scripts/check_docs.py --base origin/main
```

The scenario check parses Gherkin, expands backgrounds and checks step
matching. HTTP requests and expected runtime failures are still pending.
Follow the [contribution guide](../../CONTRIBUTING.md) and review both
translations for meaning before submitting a pull request.
