<a id="overview"></a>
# StepPort Go

StepPort Go runs Gherkin component tests with Godog. Try the
[core guide](core.md) with Go 1.26. The example includes a typed extension
and an existing Godog suite. No Docker environment is required.

<a id="design"></a>
## Run an HTTP payment

Follow the [payment guide](payments.md#run) to authorise a payment with
`httpclient` and two WireMock instances controlled by [HTTP mocks](http-mock.md). Try the
[fixtures and templates guide](resources.md) for request bodies and headers.
Configure the [HTTP client](http-client.md) and use [assertions](assertions.md)
to compare responses and save fields.
See the [grammar](design.md) and [notification examples](http-mock.md#waiting)
for asynchronous checks.

<a id="checks"></a>
## Check a contribution

Use Go 1.26, Git and Python 3.12. From the repository root on Linux or macOS,
refresh `origin/main`, stage new files and run the following commands.
The Python virtual environment is only needed for the design checks.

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
matching. Go tests run P25 and P27 locally. The separate acceptance job
covers all 29 scenarios, including the expected failures.
Follow the [contribution guide](../../CONTRIBUTING.md) and review both
translations for meaning before submitting a pull request.
