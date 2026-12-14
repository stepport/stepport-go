<a id="overview"></a>
# StepPort Go v0.2.0 release notes

[StepPort Go v0.2.0](https://github.com/stepport/stepport-go/releases/tag/v0.2.0)
adds a CLI to the Go library. The previous v0.1.0 contains only the library.
See [#46](https://github.com/stepport/stepport-go/issues/46) for the verification results.

<a id="changes"></a>
## What changed since v0.1.0

- [`stepport check`](check.md) validates configuration, feature selection and
  built-in step syntax offline. It leaves fixture resolution to execution.
- [`stepport run`](run.md) validates the selection, then runs HTTP scenarios
  sequentially against running services. It stops at the first failure.
- [`stepport snippets`](snippets.md) generates VS Code completions for all
  30 built-in steps as JSON without reading project configuration.
- [`stepport run --format junit`](run.md#junit) writes XML to standard output
  and preserves the exit status. Reports identify scenarios by file and
  line. Keep secrets out of paths and configuration keys.

<a id="compatibility"></a>
## Install v0.2.0

[Install the CLI and library](getting-started.md#consumer) from the `v0.2.0`
tag with the latest Go 1.26 patch. The public Go API, Godog v0.16.0
dependency, step patterns, configuration, fixture formats and matching
rules are unchanged. Keep [custom steps in your Go suite](core.md#existing).

The [payment suite](payments.md#run) still uses
[Playground 3ee229c](https://github.com/stepport/stepport-playground/tree/3ee229c63bd27c3c7e0066c0e28000aac178fbc0)
and WireMock 3.13.2-3. If RootlessKit reports a busy loopback port while
enabling notifications for P14 and P15, the runner retries setup once
with a new port without repeating completed payments ([#45](https://github.com/stepport/stepport-go/issues/45)).

<a id="rollback"></a>
## Return to v0.1.0

Restore the previous `go.mod`, `go.sum` and CI configuration. Remove the
v0.2.0 binary and any snippets it generated, then run `go test ./...`.
Reverting the client leaves changes made to test services in place.
