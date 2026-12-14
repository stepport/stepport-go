<a id="overview"></a>
# Complete Gherkin steps in VS Code

Use `stepport snippets` to generate workspace completions for the built-in
[step catalogue](../../spec/steps.json). The command writes JSON to standard
output. It needs no configuration, features, credentials, running services or
Docker. Custom Go steps are outside this catalogue.

<a id="install"></a>
## Try a new workspace

From a checkout containing [the command](../../cmd/stepport), build with the
latest Go 1.26 patch. The v0.1.0 tag predates the CLI. The build can download
modules. Generating snippets works offline.

```sh
demo=$(mktemp -d)
go build -o "$demo/stepport" ./cmd/stepport
mkdir "$demo/.vscode" "$demo/features"
cp examples/http/stepport.yaml "$demo/"
"$demo/stepport" snippets > "$demo/.vscode/stepport.code-snippets"
printf '%s\n' "$demo"
```

Open the printed directory as a folder in VS Code. Use a language extension
that recognises `.feature` files as `cucumber` or `gherkin`, such as
[Cucumber](https://github.com/cucumber/vscode). In an existing workspace,
copy the generated file into `.vscode/`. Review any existing file of the same
name before replacing it. Regenerate when you change StepPort revisions.
Remove just that file to uninstall the completions.

<a id="example"></a>
## Write a health check

Create `features/health.feature`. After each keyword and a space, type
`sp-` and invoke **Trigger Suggest**. Choose the prefix below and use Tab
to move between values. Keep the quotes around strings.

| Keyword | Prefix | Edit |
|---|---|---|
| When | `sp-httpclient-send` | Keep `GET /health`. |
| Then | `sp-httpclient-status` | Change `201` to `200`. |
| And | `sp-httpclient-field` | Keep `$.status` and replace `DECLINED` with `UP`. |

Save this result and [check it offline](check.md) from the same shell.

```gherkin
Feature: Service health

  Scenario: The service is up
    When I send an HTTP request to "GET /health"
    Then the HTTP response status should be 200
    And the HTTP response field "$.status" should equal "UP"
```

```sh
(
  cd "$demo"
  unset STEPPORT_HTTPCLIENT__BASEURL
  EXAMPLE_URL=http://127.0.0.1:9090 ./stepport check
)
```

Expect `Checked 1 scenario, 3 steps.` To [run the scenario](run.md), use
a dedicated test service that returns HTTP 200 and `{"status":"UP"}`.

<a id="format"></a>
## Read the output

Each JSON key is a step ID. Its entry contains the language scope, a prefix
(`sp-` plus the ID with dots replaced by hyphens), a description and an array
of body lines. See the [portable examples](../../spec/snippets.json).
The editor expands numbered fields and preserves literals like `${customerId}`
for StepPort. Tables include editable data rows. Edit JSON and YAML Doc Strings
directly after insertion.

Defaults come from [payment scenarios](payments.md). Adapt mock names,
fixtures, values and expected outcomes to your service before running.
For example, `sp-httpclient-sendInline` uses a zero amount to test rejection.
The snippets do not validate project references or create fixtures.

| Exit | Meaning |
|---|---|
| 0 | Snippets written or help requested. |
| 1 | Generation or output failed. Discard incomplete output. |
| 2 | Unexpected arguments. Only `-h` and `--help` are supported. |
