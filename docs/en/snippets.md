<a id="overview"></a>
# Complete Gherkin steps in VS Code

Type `sp-health` or `sp-payment` in an empty feature to start with a complete
scenario. Use [the CLI from this revision](steps.md#cli) for `--guided`.
The v0.5.0 CLI supports the original `stepport snippets` export.

<a id="install"></a>
## Install or refresh workspace snippets

Open your project folder in VS Code. For the exercises below, use the
StepPort Go root. Install a language extension that recognises `.feature`
files as `cucumber` or `gherkin`, such as [Cucumber](https://github.com/cucumber/vscode).

Run one block in that folder. The command generates a preview offline,
without configuration, credentials, Docker or a running service. POSIX
prompts before replacing an existing file. PowerShell asks before copying.
If you already have custom snippets in this file, decline the copy, compare
`$preview` with `.vscode/stepport.code-snippets` and merge the entries you need.

**POSIX**

```sh
preview=$(mktemp)
stepport snippets --guided > "$preview" &&
  mkdir -p .vscode &&
  cp -i "$preview" .vscode/stepport.code-snippets
```

**PowerShell 7 on Windows**

```powershell
$preview = New-TemporaryFile
stepport snippets --guided | Set-Content -LiteralPath $preview.FullName -Encoding utf8NoBOM
if ($LASTEXITCODE -ne 0) { throw 'Snippet export failed' }
New-Item -ItemType Directory -Path .vscode -Force | Out-Null
Copy-Item -LiteralPath $preview.FullName -Destination .vscode/stepport.code-snippets -Confirm
```

Repeat after changing CLI versions. Keep only one StepPort export active
to avoid duplicate suggestions. Remove just the generated entries to uninstall.

<a id="storage"></a>
## Add storage completions

With the [CLI from this revision](steps.md#cli), replace the command before
the redirection or pipe in the [installation instructions](#install) with
one of the following.

```sh
stepport snippets --catalogue redis
stepport snippets --guided --catalogue redis,postgresql
```

One export includes all 99 built-ins plus the selected steps. Choose
`redis` for eight more or `postgresql` for four. Selecting both gives 111
entries, or 113 with the two feature starters in guided mode. After a
Gherkin keyword, try `sp-redis-waitMatch` or `sp-postgresql-rows`. Guided
mode also accepts `sp-cache-waitMatch` and `sp-query-rows`. Keep the
generated escapes so the editor inserts literal JSONPath expressions.
Replace example names and fixtures with those in your [registered Go
suite](persistence-adoption.md). [Check the feature offline](check.md#storage)
with the same catalogues.

<a id="messaging"></a>
## Add RabbitMQ completions

Use one of these commands in the [installation steps](#install) with
the [CLI from this checkout](steps.md#cli).

```sh
stepport snippets --catalogue rabbitmq
stepport snippets --guided --catalogue rabbitmq,redis,postgresql
```

RabbitMQ adds five entries to the 99 built-ins. The three catalogues
together give 116 entries. Guided mode adds two starters, bringing the
totals to 106 and 118 respectively. After a Gherkin keyword, try
`sp-rabbitmq-observe` for a read-only observer or `sp-rabbitmq-send` for
a command. Guided mode also accepts `sp-messaging-observe` and
`sp-messaging-send`. Use the names and fixture paths from your
[Go suite](rabbitmq-adoption.md#overview) and [check the feature](check.md#messaging)
before running it.

<a id="objects"></a>
## Add S3 completions

With the [CLI from this checkout](steps.md#cli), use `sp-s3-present`,
`sp-s3-absent`, `sp-s3-match`, `sp-s3-waitMatch` or `sp-s3-capture` after a
Gherkin keyword.
Supply a name [registered in Go](s3.md#bindings). Both comparisons need
a [local descriptor](s3.md#match). For the [wait](s3.md#wait), set the
last field to a duration such as `3s`. After either comparison, use
[capture](s3.md#capture) to save a field such as `$.body.id` in a scenario
variable. Guided mode also accepts
`sp-objects-present`, `sp-objects-absent`, `sp-objects-match`,
`sp-objects-waitMatch` and `sp-objects-capture`.

```sh
stepport snippets --catalogue s3
stepport snippets --guided --catalogue s3
stepport snippets --guided --catalogue postgresql,rabbitmq,redis,s3
```

Use a single JSON export for your selection. Guided mode puts both
prefixes in the same entry. For example, `sp-s3-capture` and
`sp-objects-capture` insert the same step. To save a metadata field,
replace `$.body.id` with `$.metadata['report-id']` as in [P104](steps.md#objects).

Selecting S3 adds five steps for 104 entries, or 106 in guided mode.
All four catalogues together give 121 entries, or 123 in guided mode.

<a id="example"></a>
## Start with a passing scenario

Create the following two empty files in the repository root. In each file,
type its prefix on the first line and invoke **Trigger Suggest**. Accept
the completion without adding a keyword. Save the file.

| File | Prefix | What the scenario needs |
|---|---|---|
| `health-demo.feature` | `sp-health` | The [health configuration](../../examples/http/stepport.yaml) and its [UP fixture](../../examples/http/fixtures/health.json) |
| `payment-demo.feature` | `sp-payment` | The [payment configuration](../../acceptance/stepport.yaml), fixtures, Playground and two dedicated WireMock instances |

The payment completion includes [P01](learn-http.md#create)'s setup. It
generates a customer ID, activates two mocks and verifies that the bank
received exactly one call. Keep the two files outside the existing feature
directories so the original suites never run them twice.

[Check both files offline](check.md) from the repository root in a fresh
terminal without `STEPPORT_` overrides. The sample URLs satisfy the YAML.

**POSIX**

```sh
(
  cd examples/http
  EXAMPLE_URL=http://127.0.0.1:9090 stepport check ../../health-demo.feature
)
(
  cd acceptance
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  stepport check ../payment-demo.feature
)
```

**PowerShell 7 on Windows**

```powershell
$env:EXAMPLE_URL = 'http://127.0.0.1:9090'
Push-Location examples/http
try { stepport check ../../health-demo.feature } finally { Pop-Location }
$env:APP_URL = 'http://127.0.0.1:9090'
$env:CUSTOMER_URL = 'http://127.0.0.1:9091'
$env:BANK_URL = 'http://127.0.0.1:9092'
$env:PLAYGROUND_TOKEN = 'local-example'
Push-Location acceptance
try { stepport check ../payment-demo.feature } finally { Pop-Location }
```

Expect `Checked 1 scenario, 3 steps.` and `Checked 1 scenario, 8 steps.`
To execute either file, start the [health service](run.md#health) or an
[isolated payment stack](run.md#payment) with the indicated settings.
Replace `check` with `run` for that file. Expect `Passed` with the same counts.
Each payment run creates a new payment. Close the test terminal when done.

<a id="format"></a>
## Find individual actions

After a Gherkin keyword and a space, type `sp-` and choose a completion.
Use Tab to edit values without removing the quotes. Each description gives
the [family](steps.md), usage, prerequisites and related prefixes.

| Task | Original prefix | Additional guided prefix |
|---|---|---|
| Prepare headers | `sp-httpclient-headers` | `sp-options-headers` |
| Send the request | `sp-httpclient-send` | `sp-send` |
| Check the result | `sp-httpclient-status` | `sp-result-status` |

Table rows have editable fields. Edit JSON and YAML Doc Strings directly.
The editor preserves StepPort placeholders like `${customerId}`. Adapt the
[payment defaults](payments.md) to your service. Two examples intentionally
exercise failures. `sp-httpclient-sendInline` sends a zero amount and
`sp-httpmock-enableInline` serves malformed JSON. Completions do not create
fixtures or validate references.

`stepport snippets` still writes JSON to standard output with one string
prefix per built-in step ID. See the [portable examples](../../spec/snippets.json).
`--guided` gives each step an array containing that prefix and its family
alias, plus two separate starters with string prefixes. Neither export
contains custom Go steps. Output redirection works with both modes.

| Exit | Meaning |
|---|---|
| 0 | Snippets generated or help requested with `-h` or `--help`. |
| 1 | Generation or output failed. Discard incomplete output. |
| 2 | Invalid arguments. |
