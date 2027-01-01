<a id="overview"></a>
# StepPort Go

StepPort Go runs Gherkin component tests with Godog. Try the
[core guide](core.md) with the latest Go 1.26 patch (at least 1.26.12 for
the `net/http` security fixes). The example includes a typed extension and
an existing Godog suite. No Docker environment is required.

Follow the [short HTTP lesson](learn-http.md) to see a payment recover after a failed lookup.
[Run your first HTTP scenario](getting-started.md) in a clean Go module
or against an external service. [Find a step by task](steps.md) to check
a response, inspect a retry or detect a duplicate notification.
Read the [v0.9.0 candidate notes](release-notes.md) to
[check all 30 optional scenarios offline](release-notes.md#preview) or
[return to v0.8.0](release-notes.md#rollback).
[Search for a step offline](steps.md#cli) by task, ID or family.
[Complete Gherkin steps in VS Code](snippets.md) while writing features.
[Check a selection offline](check.md) before starting services.
[Run the selected HTTP scenarios](run.md) against your test environment.
[Collect JUnit XML in CI](run.md#junit) to see individual results.
[Diagnose failures](run.md#details) using safe measurements and the Examples row.
With the [CLI](getting-started.md#consumer), [choose a comparison](http-observations.md#counts),
[identify the active result](http-client.md#selection) and
[save a field or header](http-captures.md). See [how to advance an SSE stream](http-streams.md#current).

<a id="design"></a>
## Run an HTTP payment

Follow the [payment guide](payments.md#run) to authorise a payment with
`httpclient` and two WireMock instances controlled by [HTTP mocks](http-mock.md). Try the
[fixtures and templates guide](resources.md) for request bodies and headers.
Configure the [HTTP client](http-client.md) and use [assertions](assertions.md)
to compare responses and save fields.
See the [grammar](design.md) and [notification examples](http-mock.md#waiting)
for asynchronous checks.
Measure [body sizes, delivery times and retry spacing](http-measurements.md).
Test [transport failures and replay](http-resilience.md) and [64 KiB limits](http-boundaries.md).
Read [live streams](http-streams.md), verify [binary downloads](http-downloads.md)
and inspect [forms and uploads](http-forms.md).
Check [headers, cookies and OpenAPI responses](http-semantics.md),
[follow cursor pages](http-pages.md), [poll a report](http-reports.md)
or [send concurrent requests](http-concurrency.md).
Use the [optional PostgreSQL extension](postgresql.md) in a Go suite to
verify that creation and replay leave one payment row.
Compare [complete histories and typed results](postgresql.md#rows) for one customer.
Use the [optional Redis extension](redis.md) to verify that replay preserves
the payment ID and the original expiry.
Check [report snapshots](redis.md#records) by name and review the
[storage contract](persistence.md#overview) with its offline examples.
Follow the [storage adoption guide](persistence-adoption.md) to discover
optional steps, diagnose two simulated failures and return to v0.6.0.

[Observe RabbitMQ events](rabbitmq.md#overview) in a Go suite. P86
matches the authorization against the HTTP response and verifies that
an independent subscriber received its own copy. [P87–P91](rabbitmq.md#replay)
count deliveries during replay and concurrent requests and check the
payment by the ID saved from its event. [P92–P98](rabbitmq.md#refunds) send refund
commands and distinguish replays, redelivery and rejection.

[Try a stock reservation](rabbitmq-adoption.md) in an external module.
Review [messaging compatibility with v0.7.0](rabbitmq-compatibility.md)
before adopting the extension.

Use the [optional AWS S3 steps](s3.md) to check the exact key derived
from the original report ID. [Compare the body and metadata](s3.md#match)
in one read after completion, or [wait for publication](s3.md#wait)
before polling HTTP. Only confirmed absence permits another read.
A denied read fails the check. After a successful comparison,
[save the report ID](s3.md#capture) for a new HTTP request without another S3 read.
In [P105](s3.md#delayed), a third payment
arrives before release. The held report still counts two payments. A new
report counts three. If publication fails, [check the key before
requesting another report](s3.md#recovery). A lost acknowledgement can
leave a complete object behind.

For a CSV export, [compare an inventory consumer with the direct S3 client](s3-adoption.md).
Read the batch ID from verified metadata and use it for a public HTTP lookup.
Review [compatibility with v0.8.0 and the limits of local S3 testing](s3-compatibility.md)
before trying the extension.

<a id="compatibility"></a>
## Check compatibility

Use the [v0.5.0 baseline and comparison sheet](author-baseline.md) to compare
the work of writing a test and the defects it catches.
See [what to teach first](http-decisions.md), the [six tasks](author-review.md),
the [comparison matrix](http-equivalence.md) and the [compatibility results](http-compatibility.md).

Compare three test-only experiments with the existing steps for
[ordered retries](pilot-attempts.md), [response checks](pilot-responses.md)
and [mock captures](pilot-captures.md). Run them separately with
`python3 scripts/run_payment.py --pilots`. The public catalogue stays unchanged.

Pin the StepPort Go revision in your module. The API can change before
v1.0.0. When upgrading, compare the exported Go API, [step patterns](../../spec/steps.json),
YAML settings, fixture formats and matching rules. Run your existing features
and [custom steps](core.md#existing) against the candidate. The Playground
has its own version and the [acceptance runner](payments.md#run) pins its commit.

<a id="checks"></a>
## Check a contribution

Use Go 1.26, Git and Python 3.12. From the repository root on Linux or macOS,
refresh `origin/main`, stage new files and run the following commands.
The Python virtual environment is only needed for the design checks.

```sh
go vet ./...
go test -race -shuffle=on -cover ./...
python3 scripts/check_consumer.py
python3 -m venv .venv
.venv/bin/python -m pip install --only-binary=:all: --require-hashes -r scripts/requirements.txt
.venv/bin/python -B -m unittest discover -s scripts -p 'test_*.py'
.venv/bin/python -B scripts/check_scenarios.py
python3 scripts/check_docs.py --base origin/main
```

The scenario check parses Gherkin, expands backgrounds and verifies step
matching. Go tests require every registered example in a success scenario
and check P25 and P27 locally. Run the [HTTP suite](payments.md#run) for
P01–P29 and P32–P77, the [PostgreSQL suite](postgresql.md#run) for P30, P82, P83 and P85 and the
[Redis suite](redis.md#run) for P31, P78–P81 and P84.
Run the [RabbitMQ suite](rabbitmq.md#run) twice for P86–P98 and
the [warehouse example](rabbitmq-adoption.md#live).
Run the [S3 suite](s3.md#run) twice for P99–P105 and the recovery checks.
Use the [contribution guide](../../CONTRIBUTING.md) for
lint, vulnerability checks and fuzzing. Review both translations for meaning
before submitting a pull request.
