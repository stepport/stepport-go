<a id="overview"></a>
# StepPort Go v0.6.0 release notes (draft)

Find a step by task, catch a missing fixture before sending a request and
diagnose a failed payment without repeating it. The candidate adds **six
HTTP steps** and keeps all 93 patterns from v0.5.0.

[Install the candidate](getting-started.md#consumer) using
[commit 8b12992](https://github.com/stepport/stepport-go/commit/8b129920d33cbb2779e2200e21c46202f313fadb).
The published release is [v0.5.0](https://github.com/stepport/stepport-go/releases/tag/v0.5.0).
Follow [#125](https://github.com/stepport/stepport-go/issues/125) for verification.

<a id="changes"></a>
## What changed since v0.5.0

| Phase | What to try |
|---|---|
| 1. Learn | Start with the [three-step health check](learn-http.md#health), create a payment and trace a retry. The [task index](steps.md) groups the 99 built-in steps into 29 families across four levels. |
| 2. Find and diagnose | Search offline with [`stepport steps retry`](steps.md#cli). Generate [guided snippets](snippets.md) with `snippets --guided`. Run [`check --strict`](check.md#strict) before sending and use [`run --details`](run.md#details) on the first execution. |
| 3. Choose the evidence | Count calls with one numeric form, check a named response without switching, save a download header and separate reading an SSE event from inspecting it. |
| 4. Compare alternatives | The [retry table](pilot-attempts.md) saves three lines in P10 and adds one in P11. [Grouped response checks](pilot-responses.md) miss a currency change caught by the body fixture. [Grouped captures](pilot-captures.md) change when values are saved. All three pilots remain test-only. |
| 5. Decide what to keep | The [comparison matrix](http-equivalence.md) and [recommendations](http-decisions.md) show where shorter checks lose evidence. No steps are deprecated. The [six tasks](author-review.md) have no recorded author sessions, so learning and repair times remain unknown. |

<a id="steps"></a>
## Try the six additions

| Step ID | Behavior and example |
|---|---|
| `httpmock.countExact` | [P69](http-observations.md#counts) compares a single observation against any nonnegative count. Keep a [window](http-observations.md#windows) to catch a late duplicate. |
| `httpclient.namedStatus` | [P71](http-client.md#selection) checks the POST's 202 while the final GET stays selected. Select the POST explicitly to check its body. |
| `httpclient.downloadSaveHeader` | [P55](http-captures.md#headers) saves one header from the last completed download. The digest check now accepts a placeholder. Keep an independent expected digest for the bytes you requested. |
| `httpclient.nextEvent` | [P49](http-streams.md#current) reads one SSE event. The existing combined step also advances, so use only one form per event. |
| `httpclient.eventType` | Check the current event type without reading ahead. |
| `httpclient.eventID` | Check the same ID again after another request. A skipped event can still leave the expected final state. |

<a id="preview"></a>
## Check five scenarios without Docker

After the [candidate quickstart](getting-started.md#consumer), return to the
repository root in the same POSIX shell. Keep `consumer` set. Look up the
named status step and check the retry, stream, download, page and report
examples from the same revision as the CLI.

```sh
(
  set -e
  preview=$(mktemp -d)
  git archive 8b129920d33cbb2779e2200e21c46202f313fadb acceptance | tar -xf - -C "$preview"
  cd "$preview/acceptance"
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  "$consumer/bin/stepport" steps --id httpclient.namedStatus
  "$consumer/bin/stepport" check --strict --tags '@P10,@P49,@P55,@P69,@P71'
)
```

Expect `Checked 5 scenarios, 97 steps.` on stdout. The [strict check](check.md#strict)
also writes `deferred:` warnings to stderr for dynamic values. They need
a live run and do not change the success exit code. No requests are sent.

The [payment suite](payments.md#run) runs 75 HTTP scenarios plus one P01
replay with [Playground 32356f1](https://github.com/stepport/stepport-playground/tree/32356f1fb97abb5fa043a48d43616f5cdcfe7830)
and WireMock 3.13.2-3. [P30](postgresql.md#run) and [P31](redis.md#run)
run separately. The [compatibility comparison](http-compatibility.md#inputs)
uses the same independently verified Playground revision for both versions.

<a id="compatibility"></a>
## Upgrade from v0.5.0

1. Use Go 1.26.12 or a newer 1.26 patch. Install the CLI and library at the
   same revision. The existing Go API, dependencies, Godog v0.16.0, YAML
   settings and fixture formats remain compatible. PostgreSQL and Redis
   still require explicit registration in Go. Tools can read the
   [task map](../../spec/step-families.json) as a JSON string with
   [`spec.StepFamilies()`](../../spec/families.go).
2. Run your [existing Godog suites](core.md#existing) to catch overlaps
   with the six new patterns. Keep the default `check` for step matching.
   Opt into `--strict` when the fixtures are available locally.
3. Keep the default `snippets` export for consumers expecting a single
   prefix per step. All 93 existing keys retain their prefixes and bodies.
   Descriptions changed. In `--guided`, each step has a list of prefixes.
   The two extra starters, `sp-health` and `sp-payment`, use strings.
4. Default text, JUnit and exit codes are unchanged. With `run --details`,
   a failure produces JSON on stderr. JUnit includes the diagnostic in the
   XML on stdout. Keep the streams separate. Use the reported units for
   timing comparisons. Client durations use ns and provider times use ms.

<a id="rollback"></a>
## Return to v0.5.0

Restore your earlier features, custom definitions, module files and CI
commands. Remove calls to `spec.StepFamilies()`, the new CLI options and
the `steps` command. Restore literal download digests and previous snippets.
Run the following in the temporary [quickstart module](getting-started.md#consumer)
to reinstall the published release and generate a snippet preview.

```sh
cd "$consumer"
revision=v0.5.0
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$consumer/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check
snippets=$(mktemp "$consumer/snippets.XXXXXXXX")
"$consumer/bin/stepport" snippets > "$snippets"
echo "$snippets"
```

The binary's `mod` line and `go list -m` should both show `v0.5.0`.
Expect both Go tests to pass and `Checked 1 scenario, 3 steps.`
Review the preview before replacing a [workspace export](snippets.md#install).
Rolling back StepPort leaves external service data intact.
