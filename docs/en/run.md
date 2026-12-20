<a id="overview"></a>
# Run HTTP scenarios from the command line

Use `stepport run` to execute built-in HTTP scenarios without writing a Go
test. Run only trusted features against dedicated test services. A scenario
can send credentials, change application data and configure WireMock.
[Check the selection offline](check.md) first.

<a id="health"></a>
## Test a running service

From a checkout containing [the CLI](../../cmd/stepport), build with the
latest Go 1.26 patch. The v0.1.0 tag predates this command. The binary
needs no Docker installation or Go toolchain at runtime.

Use a test service at the address below or change `EXAMPLE_URL` to its
base URL. The [health example](../../examples/http/features/health.feature)
expects `GET /health` to return HTTP 200 and `{"status":"UP"}`.
The CLI connects to a running service. It does not start one.

```sh
bin=$(mktemp -d)
go build -o "$bin/stepport" ./cmd/stepport
(
  cd examples/http
  unset STEPPORT_HTTPCLIENT__BASEURL
  export EXAMPLE_URL=http://127.0.0.1:9090
  "$bin/stepport" check
  "$bin/stepport" run
)
```

Expect `Checked 1 scenario, 3 steps.` followed by `Passed 1 scenario, 3 steps.`
A failed status assertion identifies the feature, line and `httpclient.status`.
The CLI omits the step text, scenario name, payloads and raw Godog report.
Keep sensitive data out of file names and configuration keys.

<a id="payment"></a>
## Authorise a payment

Start a fresh [Playground stack](https://github.com/stepport/stepport-playground/blob/f12d9f4f491fa23d996a65f67bf8d41ee70eb90b/docs/en/index.md#run)
in another terminal with the default ports, synthetic token and notifications
disabled. Keep it running. From the StepPort Go root, use the same binary
and a shell without inherited `STEPPORT_` overrides. These overrides take
[precedence](core.md#config) over the example URLs.

```sh
(
  cd acceptance
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  "$bin/stepport" run --config stepport.yaml --tags '@P01' features
)
```

Expect `Passed 1 scenario, 8 steps.` The [scenario](../../acceptance/features/authorization.feature)
creates a payment and checks the bank call. StepPort cleans up its
[WireMock mappings and events](http-mock.md#isolation) on success, failure
and cancellation. A cleanup failure makes the command fail. Check the
instance before reusing it. Requests already sent and application changes
are not rolled back. Run `docker compose down` in the Playground checkout
to stop this stack and discard its in-memory payments.

<a id="junit"></a>
## Collect JUnit XML in CI

Use `run --format junit` to write one XML report to standard output.
Diagnostics stay on standard error. The default is `--format text`.
Try the binary and service from the [health example](#health).

```sh
reports=$(mktemp -d)
(
  cd examples/http
  unset STEPPORT_HTTPCLIENT__BASEURL
  export EXAMPLE_URL=http://127.0.0.1:9090
  "$bin/stepport" run --format junit > "$reports/health.xml"
)
```

Expect one passing case named `features/health.feature:3`. In the
[payment example](#payment), add `--format junit` before `--tags` and
redirect stdout to a fresh file in the same invocation. Running the
command twice can create two payments.

Configure CI to collect the report even on exit 1 and retain the command's
exit status. The CLI writes after cleanup. A write failure can leave partial
XML. Discard incomplete output and check the service state before retrying.
Invalid flags or line selections exit 2 without a report.

The [sample report](../../spec/junit.xml) illustrates a hypothetical failure
in P02 after P01 passed. Each selected scenario appears once in the
`StepPort` suite, identified by feature path and line. Outlines use the
Examples row. Times are in seconds. Keep paths free of secrets. The report
omits tags, scenario names, step text, payloads and raw errors.

| Result | XML |
|---|---|
| Passed | A `testcase` without child elements |
| Failed step | `failure` with the step location and ID |
| Cancellation or cleanup failure | `error` including any simultaneous step failure |
| Selected but never started | `skipped` with zero duration |

An invalid configuration, invalid feature or empty selection produces a
single `validation` error before any request. A run that fails outside
scenario hooks can add an `execution` error. Filtered scenarios are omitted.

<a id="details"></a>
## Diagnose a failure

Use a CLI [built from this checkout](steps.md#cli). The published v0.5.0
predates `--details`. Add it on the **first** run to preserve evidence
without repeating a payment. In the [health example](#health), the command
works with either output format.

```sh
stepport run --details --format junit
```

On exit 1, read one JSON object on stderr. With JUnit, the same JSON appears
in the failure or error message and element text. A passing run keeps the
usual summary or XML. Without the flag the existing outputs are unchanged.

Suppose a payment expected 201 and received 503. A status assertion on
line 4 of the Background can fail for the Examples row on line 9.

```json
{"file":"payments.feature","line":4,"examples_row":9,"step":"httpclient.status","operation":"compare response status","category":"mismatch","expected":201,"actual":503,"unit":"status","relation":"exactly","hint":"Check the selected response and the service's expected status."}
```

| Category | Next action |
|---|---|
| `configuration`, `validation` | Check YAML, environment overrides, paths, tags and feature syntax. |
| `unknown_step`, `argument` | [Look up the pattern and example](steps.md#cli), including the table or Doc String. |
| `unresolved_reference` | Run [check --strict](check.md#strict) and check aliases, fixtures and the order of captures. |
| `transport` | Check connectivity and timeouts. A completed 503 is an HTTP response. |
| `selection` | Verify that the named response or numbered attempt exists. |
| `unavailable` | Check whether the provider captured timing or bytes. Missing evidence cannot prove a zero. |
| `mismatch` | Compare the numbers in the reported unit and check the selected operation. |
| `step`, `execution`, `cleanup`, `output` | Follow the hint. Verify cleanup and the report destination before retrying. |

Status, byte counts, call counts and timing bounds can include `expected`,
`actual`, `unit` and `relation`. Client durations use nanoseconds (`ns`).
For `httpmock.spacingMaximum`, 36 expected and 159 actual in `ms` means
the second start exceeded the allowed interval on the provider clock.
[Check both attempts](steps.md#spacing) before changing the bound.

Fields without evidence are omitted. The [intentional failures](../../spec/diagnostics.json)
illustrate the limit. P25 identifies a fixture reference, P26 hides both
amounts and P27 reports 201 and 401 without the token. Keep credentials out
of feature paths. The CLI omits argument values, names, headers, bodies
and nested error messages. A simultaneous cancellation, cleanup failure or
report write failure sets `cancelled`, `cleanup_failed` or `output_failed`
on stderr. Check for partial XML if the destination failed.

<a id="contract"></a>
## Select scenarios and handle failures

`run` uses the same [configuration, paths and tag expressions](check.md#selection)
as `check`. Supply flags before paths. Defaults are `stepport.yaml`,
`features/` and `~@expected-failure`. An explicit `--tags` replaces the filter.
Avoid overlapping paths. If different paths select the same feature file,
the command fails before sending any request.
Use tags to select a scenario. The command rejects `file:line` to avoid
running additional scenarios when Godog reads the validated features from memory.

The command checks the entire selection before sending requests, then runs
the checked feature contents sequentially in strict mode. It resolves
fixtures and placeholders during execution. It stops at the first failure.
An interrupt or SIGTERM cancels the active operation and allows cleanup.
Use a [Go suite](core.md#existing) for custom steps and the
[payment runner](payments.md#run) to verify intentional failures and all
test environments. In the CLI an expected failure still exits with an error.

| Exit | Meaning |
|---|---|
| 0 | Every selected scenario passed, or help was requested. |
| 1 | Validation, execution, cleanup or output failed, or execution was cancelled. |
| 2 | Invalid command, flags, tag expression or line selection. |
