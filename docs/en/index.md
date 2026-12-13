<a id="overview"></a>
# StepPort Go

StepPort aims to let teams describe component tests in Gherkin, YAML and
fixtures. A Go suite will run the scenarios with Godog. The service under
test can use any language.

<a id="design"></a>
## Review the design

Start with the [payment scenarios](https://github.com/stepport/stepport-go/issues/2).
For example, when a bank declines a payment, a useful test checks both the
result returned to the caller and how many times the service contacted the
bank. The proposed `httpclient` and `httpmock` extensions separate those roles.

The [Playground](https://github.com/stepport/stepport-playground) will provide
the service. Acceptance tests belong here and will use a pinned revision.
Portable examples and schemas will live in `spec/`. The grammar and Go API
are still proposals.

<a id="checks"></a>
## Check a contribution

There is no Go package to build yet. With Git and Python 3.12, run these
checks from the repository root after staging new files. Update
`origin/main` first.

```sh
python3 -B -m unittest discover -s scripts -p 'test_*.py'
python3 scripts/check_docs.py --base origin/main
```

Follow the [contribution guide](../../CONTRIBUTING.md) and review both
translations for meaning before submitting a pull request.
