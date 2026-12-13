<a id="overview"></a>
# StepPort Go

StepPort aims to let teams describe component tests in Gherkin, YAML and
fixtures. The proposed Go suite uses Godog. The service under test can
use any language.

<a id="design"></a>
## Review the design

Read the [payment scenarios](payments.md) and [draft step grammar and Go API](design.md).
The examples are proposals. There is no Go package to install or service to run yet.

<a id="checks"></a>
## Check a contribution

Use Git and Python 3.12. From the repository root on Linux or macOS,
refresh `origin/main`, stage new files and run the following commands.
Only the first two commands set up the environment.

```sh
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
