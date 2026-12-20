<a id="overview"></a>
# Check HTTP scenarios offline

Before starting a service, use `stepport check` to catch an empty tag selection,
a configuration error or a step that the built-in HTTP suite cannot recognise.
The command reads local files and environment variables. It starts no scenarios
and sends no requests to your service or WireMock.
To execute the checked scenarios, use [stepport run](run.md).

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
The first command checks P01 with its Background. The second deliberately
misses every scenario and should exit with status 1.

```sh
(
  cd acceptance
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  "$bin/stepport" check --config stepport.yaml --tags '@P01' features
  "$bin/stepport" check --tags '@P99' features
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
[your own runner](core.md#existing) to check them. The command does not
resolve scenario placeholders, read referenced fixtures, verify endpoint
or mock references, or interpret argument values and response assertions.
For example, P25 matches the grammar even though its request fixture is
intentionally missing. Run the [payment suite](payments.md#run) to verify
actual behaviour.
