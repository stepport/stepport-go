<a id="overview"></a>
# StepPort Go v0.5.0 release notes

StepPort Go v0.5.0 adds **63 HTTP steps**, bringing the [built-in catalogue](../../spec/steps.json)
from 30 to 93. A payment test can now prove that retries preserved the
request, a stream delivered data before it closed or competing writes
produced a single winner.

[Install the CLI and library](getting-started.md#consumer) from the
[v0.5.0 tag](https://github.com/stepport/stepport-go/releases/tag/v0.5.0).
See [#97](https://github.com/stepport/stepport-go/issues/97) for the release checks.

<a id="changes"></a>
## What changed since v0.4.0

| Phase | New steps | What you can verify |
|---|---:|---|
| Mock reliability | 18 | Detect unexpected [provider traffic](http-observations.md), pair requests with replies, check call order and catch late duplicates. |
| HTTP measurements | 12 | Measure [body bytes and delivery times](http-measurements.md). Distinguish slow headers from a slow body, then check provider service time and retry spacing. Body bytes exclude headers and transfer framing. |
| Transport resilience | 4 | Distinguish [timeouts, cancellation, disconnects and incomplete bodies](http-resilience.md). Check safe replay and [64 KiB payload boundaries](http-boundaries.md). |
| Streams and files | 18 | Read [SSE, NDJSON and CSV](http-streams.md) incrementally. Check trailers, [ranges, gzip sizes and SHA-256](http-downloads.md), then inspect [forms and multipart uploads](http-forms.md). |
| HTTP semantics and concurrency | 11 | Check [cookies, ETags, content negotiation and response contracts](http-semantics.md), follow [cursor pages](http-pages.md), [poll a 202](http-reports.md) without resubmitting and [race two edits](http-concurrency.md). |

<a id="preview"></a>
## Check five scenarios without Docker

After the [quickstart](getting-started.md#consumer), return to
the repository root in the same shell. Keep `consumer` set. Use the scenarios
from the same tag as the CLI. The current checkout uses newer steps in P49.

```sh
(
  set -e
  preview=$(mktemp -d "$consumer/preview.XXXXXXXX")
  git archive v0.5.0 acceptance | tar -xf - -C "$preview"
  cd "$preview/acceptance"
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  "$consumer/bin/stepport" check --tags '@P04,@P34,@P44,@P49,@P77'
)
```

Expect `Checked 5 scenarios, 75 steps.` The [offline check](check.md)
reads configuration and matches steps. To exercise the HTTP behaviour,
run the [75 HTTP scenarios](payments.md#run) with [Playground 32356f1](https://github.com/stepport/stepport-playground/tree/32356f1fb97abb5fa043a48d43616f5cdcfe7830)
and WireMock 3.13.2-3. [P30](postgresql.md#run) and [P31](redis.md#run)
use separate PostgreSQL and Redis stacks, bringing the total to 77.

<a id="compatibility"></a>
## Upgrade from v0.4.0

1. Use the latest Go 1.26 patch. Update the CLI and library together. The
   module dependencies, Godog v0.16.0, existing step patterns, YAML settings
   and fixture formats are unchanged. Both storage extensions remain opt-in
   for Go suites. The new [Scenario.MatchFixtureCandidates](assertions.md#extensions)
   method returns the zero-based indices of all matching values in input order.
2. Regenerate [VS Code snippets](snippets.md) and run existing Godog suites
   to detect conflicts with [custom steps](core.md#existing). Run `stepport check`
   on features that use only built-in steps.
3. Keep a dedicated, complete [WireMock journal](http-observations.md#scope).
   Duplicate event IDs, events from other mappings and missing headers during request
   comparison can now fail checks. Administrative errors omit mapping IDs.
   Review test doubles and any assertions on error text.
4. Use an explicit [attempt](http-resilience.md#attempts) to inspect a transport
   failure. Ordinary sends still fail on transport errors. Streams, page reads,
   report polling and concurrent groups use fresh HTTP/1.x connections with
   redirects and implicit retries disabled. Groups contain 2–8 requests within
   one scenario. The suite remains sequential.
5. Enable [response validation](http-semantics.md) only where needed. It
   checks a subset of OpenAPI 3.1.0 and JSON Schema 2020-12 for selected
   JSON responses. Schema references must stay within the local document.

<a id="rollback"></a>
## Return to v0.4.0

Restore your previous features, custom steps, module files and CI settings.
Remove uses of the new method and HTTP steps. Keep both optional extensions
if needed. In the quickstart shell, reinstall the published library and CLI.

```sh
cd "$consumer"
revision=v0.4.0
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$consumer/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check
mkdir -p "$consumer/.vscode"
"$consumer/bin/stepport" snippets > "$consumer/.vscode/stepport.code-snippets"
```

Both the binary's `mod` line and `go list -m` should show `v0.4.0`.
Expect both Go tests to pass and `Checked 1 scenario, 3 steps.`
Rolling back StepPort leaves external service data intact.
