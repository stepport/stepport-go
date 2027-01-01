<a id="overview"></a>
# Check scenarios offline

Before starting a service, use `stepport check` to catch an empty tag selection,
a configuration error or a step that the built-in HTTP suite cannot recognise.
The command reads local files and environment variables. It starts no scenarios
and sends no requests to your service or WireMock.
Use [stepport run](run.md) for built-in steps. For [storage](#storage),
[RabbitMQ](#messaging) and [S3](#objects), execute the scenarios in Go.

<a id="example"></a>
## Try the HTTP example

Use a checkout containing [the command](../../cmd/stepport/main.go) and
the latest Go 1.26 patch. The v0.1.0 tag predates the CLI. From the repository
root, build once and check the [health feature](../../examples/http/features/health.feature).
The build may download Go modules. The binary needs no Go installation or Docker.

```sh
bin=$(mktemp -d)
go build -o "$bin/stepport" ./cmd/stepport
(
  cd examples/http
  unset STEPPORT_HTTPCLIENT__BASEURL
  EXAMPLE_URL=http://127.0.0.1:9090 "$bin/stepport" check
)
```

Expect `Checked 1 scenario, 3 steps.` even with the service stopped.
Copy the binary to your PATH to check another project. Run it in the directory
containing `stepport.yaml` and `features/`, or pass `--config FILE` and one or
more feature files or directories. Paths are relative to the working directory.
Supply each file once. Different paths to the same file are rejected when
checking whole features.
Put flags before paths. The usual [configuration rules](core.md#config) apply,
including environment overrides.

<a id="selection"></a>
## Select a payment

Use the same binary from the repository root. The URLs and token below
satisfy the [payment configuration](../../acceptance/stepport.yaml).
The first command checks P01 with its Background. The second both requires
and excludes P01, so it selects no scenarios and should exit with status 1.

```sh
(
  cd acceptance
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  "$bin/stepport" check --config stepport.yaml --tags '@P01' features
  "$bin/stepport" check --tags '@P01 && ~@P01' features
)
```

Expect `Checked 1 scenario, 8 steps.` followed by `no scenarios selected`.
The default filter is `~@expected-failure`. An explicit `--tags` replaces it.
Use `@P01,@P02` for either tag, `&&` for both conditions and `~` for negation.
Quote expressions such as `'@needs-authorization && ~@expected-failure'`.
The leading `@` is optional. Tag names accept letters, digits and `_ . : + / -` without spaces.
Godog parses the supplied files before filtering, includes inherited tags
and counts each Scenario Outline example separately.

| Exit | Meaning |
|---|---|
| 0 | All selected steps passed the offline checks, or help was requested. |
| 1 | Configuration, feature parsing, selection or step validation failed. |
| 2 | Invalid command, flags or tag expression. |

<a id="strict"></a>
## Catch missing files and references

Add `--strict` to `check` when you have the project fixtures locally. Use
the binary built above from this checkout. Try these
[intentional failures](../../acceptance/features/diagnostics.feature)
from the repository root. The final command deliberately exits with code 1.

```sh
(
  cd acceptance
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  "$bin/stepport" check --tags '@P25,@P26,@P27'
  "$bin/stepport" check --strict --tags '@P26,@P27'
  "$bin/stepport" check --strict --tags '@P25'
)
```

The default check accepts all three scenarios. Strict mode accepts P26 and
P27 because the wrong amount and unexpected status require a real response.
P25 fails at `diagnostics.feature:6` on `httpclient.sendFile` because the
request fixture is missing. For an outline the diagnostic also identifies
the Examples row. Each selected row starts with its own Background and
empty scenario state.

| What to check | What strict mode can establish |
|---|---|
| Target | An endpoint alias exists, or a target specifies a method with an HTTP URL or a path relative to `baseURL`. |
| Files | Literal paths point to regular files under `fixtures`. The check also follows selected mock definitions to their response files. It does not follow external links. |
| Setup | A mock was enabled, a request was named and sent, or a stream was opened before a step uses it. A scenario key must exist before a step interpolates it. |
| Limits | Examples include status codes from 100 to 599, attempt numbers starting at one, positive timeouts and the [download limits](http-downloads.md). |

Use [one numeric count](http-observations.md#counts) for all rows of an
outline. The natural phrases still accept `should not have been called` for zero
and `should have been called once` for one. The `times` form starts at two.
These rules differ from [counts over a window](http-observations.md#windows).

Read `deferred:` on stderr as a reminder to verify the value at runtime.
The command never executes a template function, generates a UUID or reads a
response. It tracks which values could have been saved and leaves their
contents and nested fields unresolved. A warning alone preserves exit code
0 and the normal stdout summary. Deferring a path or name does not enable
interpolation in a slot that requires a literal at runtime.

<a id="storage"></a>
## Check Redis and PostgreSQL offline

Use the [CLI from this revision](steps.md#cli). Select `--catalogue redis`,
`--catalogue postgresql` or `--catalogue redis,postgresql` before the paths.
Start at the repository root without `STEPPORT_` overrides. Run the check
from the directory where the configured fixture root resolves. The example
uses local values for the required HTTP settings.

```sh
(
  cd acceptance/redis
  APP_URL=http://127.0.0.1:8080 CUSTOMER_URL=http://127.0.0.1:8081 \
  BANK_URL=http://127.0.0.1:8082 PLAYGROUND_TOKEN=offline \
  stepport check --strict --catalogue redis --tags @P84 features
)
```

With or without `--strict`, the selected storage steps must match exactly
one form and accept no table or Doc String. The checker verifies relative
fixture paths, supported formats, literal names, placeholder syntax, positive
wait durations and JSONPath selectors. It checks static Redis matchers and
PostgreSQL bindings, row shapes, compatible cell types and ordering mode.
Add `--strict` for the additional [HTTP checks](#strict).

Each storage step that passes these checks writes a warning to stderr.
For example, P84 includes this line.

```text
stepport check: features/reports.feature:114: redis.capture: deferred: run the registered Go suite to verify the selected snapshot and field
```

The summary stays on stdout. Exit 0 can include deferred checks. Only the
[registered Go suite](persistence-adoption.md) can confirm names, generated
values, custom matchers, column definitions, actual rows, expiry, captures
and timing. A missing file, unselected step or empty filter fails with 1.
An unknown or repeated catalogue name fails with 2. `stepport run` rejects
the flag and rejects selected storage steps before sending any requests.

<a id="messaging"></a>
## Check RabbitMQ scenarios offline

From the repository root, use the [CLI from this checkout](steps.md#cli)
with `STEPPORT_` overrides unset. Use distinct mock URLs because the
scenarios observe both providers. No broker URL or credentials are needed.

```sh
(
  cd acceptance/rabbitmq
  APP_URL=http://127.0.0.1:8080 CUSTOMER_URL=http://127.0.0.1:8081 \
  BANK_URL=http://127.0.0.1:8082 PLAYGROUND_TOKEN=offline \
  stepport check --strict --catalogue rabbitmq features
)
```

Expect `Checked 13 scenarios, 382 steps.` on stdout. Each selected
[RabbitMQ step](steps.md#messaging) must match one form without a Data
Table or Doc String. The checker verifies literal names, JSONPath syntax,
durations above zero through one minute, counts from 0 to 4096 and JSON
or YAML files under the fixture root. It checks placeholder syntax, static
event matchers and command properties, typed headers and body shape.
It rejects impossible capture paths such as `$.properties.typo` and
reserved header names even when the suffix comes from a placeholder.
The actual fields in the event body still depend on the delivery.

Add `--strict` to check scenario references and observer setup. Start
each observer once before using it. Before capture, match an event or
verify a count of one on that observer. A typo, missing fixture or
invalid argument fails with 1. A diagnostic identifies the file and
line and omits the step text and fixture data.

`deferred:` on stderr leaves a successful check at exit 0. Only the
[registered Go suite](rabbitmq-adoption.md#overview) can verify bindings,
configured limits, dynamic values, live topology, actual deliveries and
capture uniqueness. For commands, verify routing, confirmation and the
consumer effect. The CLI runs no hooks and publishes nothing. To check
a mixed feature select `--catalogue rabbitmq,redis,postgresql` before
the paths. Unknown or repeated names fail with 2. `stepport run` rejects
the flag and handles only built-ins.

<a id="objects"></a>
## Check S3 scenarios offline

From the repository root, use the [CLI from this checkout](steps.md#cli)
with `STEPPORT_` overrides unset. No S3 endpoint or credentials are needed.

```sh
(
  cd acceptance/s3
  APP_URL=http://127.0.0.1:8080 PLAYGROUND_TOKEN=offline \
  stepport check --strict --catalogue s3 features
)
```

Expect `Checked 7 scenarios, 168 steps.` on stdout. With or without
`--strict`, each [S3 step](steps.md#objects)
requires a literal binding name matching `^[A-Za-z_][A-Za-z0-9_]{0,62}$`
and takes no Data Table or Doc String. A `deferred:` diagnostic leaves
the binding, variable values and actual read to the [Go suite](s3.md#bindings).
For example, this line on stderr accompanies exit code 0 for the
unchanged [P99 scenario](../../acceptance/s3/features/reports.feature).

```text
stepport check: features/reports.feature:17: s3.present: deferred: run the registered Go suite to verify the S3 binding, exact key, permissions and object availability
```

With exit code 1, use the file, line and step ID to locate the error.
For `cannot read the local S3 descriptor under the fixture root`, check
the relative path in the step and the project's fixture root. Changing
AWS credentials cannot fix a local file error.

For [`s3.waitMatch`](s3.md#wait), both modes require a literal, positive
Go duration of at most `3s`. They reject placeholders such as `${timeout}`.
For both `s3.match` and `s3.waitMatch`, they validate the [descriptor](s3.md#match), the
local files it names, static lengths and the syntax of templates and
JSON matchers. They also check the format of `sha256` or the fixture
named by `sha256From`. `--strict` checks references in metadata values,
`lengthFrom` and the structured body against earlier scenario definitions.
Binary fixtures remain literal in both modes. Strict mode also rejects
a known SHA-256 that disagrees with the local bytes or a length template
whose literal text alone exceeds their size. Check the exact bytes,
including trailing newlines. The suite verifies the rendered values,
the configured byte limit and the S3 response.

For [`s3.capture`](s3.md#capture), both modes check the JSONPath and the
top-level variable name. `--strict` requires a preceding comparison on the
same binding in this scenario. A presence or absence check on that binding
clears the selection. The latest comparison must use `json` for a body field
or name the requested metadata in its descriptor. Later steps may reference
the variable. Only the suite can confirm the exact key and a single
non-null value.

<a id="limits"></a>
## Understand the result

The command validates the configuration with the core, `httpclient` and
`httpmock`. It checks [step patterns](../../spec/steps.json) and requires
at least one data row for table steps. [Multipart forms](http-forms.md#multipart)
use `name`, `type`, `value`, `file`. Other tables use `name`, `value`. Doc Strings need
a supported [format label](resources.md#formats). Mock and [concurrent request](http-concurrency.md) steps
accept only JSON and YAML. It reports the first failing step by file and
line without echoing its text. Keep sensitive data out of file names and keys.

Custom extensions and native Godog steps are outside this catalogue. Use
[your own runner](core.md#existing) to check them. The default check skips
referenced fixtures and the extra validations above. Even in strict mode,
the command checks only selected literal arguments. It cannot prove
that response selectors, payloads, timings or side effects satisfy a test.
Run the [payment suite](payments.md#run) to verify actual behaviour.
