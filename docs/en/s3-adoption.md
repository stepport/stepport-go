<a id="overview"></a>
# Check an inventory CSV export

A warehouse publishes a stock snapshot asynchronously. Can a client
read the right file and use the batch ID in its metadata? Try the
[consumer](../../scripts/testdata/inventory) with Go 1.26, Python 3.12
and a C compiler on a POSIX host. From the repository root run

```sh
python3 -B scripts/run_inventory.py
```

The [runner](../../scripts/run_inventory.py) builds a fresh module with
`GOWORK=off` and a local replacement for this checkout. It launches
two concurrent test processes with the race detector. Each case starts
the [application](../../scripts/testdata/inventory/app/main.go) in its own
process and uses a fresh loopback object store. The application imports
only the Go standard library. No Playground, Docker or AWS account is
required. Building may download modules.

<a id="install"></a>
## Install the sample in a temporary module

For your own module, follow the [v0.9.0 quickstart](getting-started.md#consumer)
and [install the S3 extension](s3.md#bindings) using the same tag.

The sample below builds the CLI and library from the same checkout.
Leave `STEPPORT_` overrides unset. The commands retain a copy for editing
in `$tmp`.

```sh
root=$(pwd)
tmp=$(mktemp -d)
cp -R scripts/testdata/inventory "$tmp/consumer"
go build -o "$tmp/stepport" ./cmd/stepport
(
  cd "$tmp/consumer"
  export GOWORK=off
  go mod init example.test/inventory
  "$tmp/stepport" steps --catalogue s3 --family objects
  "$tmp/stepport" snippets --catalogue s3 --guided > "$tmp/inventory.code-snippets"
  INVENTORY_URL=http://127.0.0.1:1 "$tmp/stepport" check --strict --catalogue s3
  go mod edit -require=github.com/stepport/stepport-go@v0.0.0 -replace=github.com/stepport/stepport-go="$root"
  go mod tidy
  go mod verify
  go build -o "$tmp/inventory" ./app
  INVENTORY_APP="$tmp/inventory" go test -race -count=1 -timeout=45s .
)
```

Expect five optional forms, 106 guided completions and
`Checked 1 scenario, 7 steps.` The loopback placeholder satisfies the HTTP
configuration. [Deferred checks](check.md#objects) run in the Go suite.
The executable path is absolute. The test supplies the real local address
to [stepport.yaml](../../scripts/testdata/inventory/stepport.yaml).

<a id="flow"></a>
## Verify one export

1. The [feature](../../scripts/testdata/inventory/features/export.feature)
   submits one `POST /exports` and expects 202. The writer sends one
   conditional PUT. The [fixture](../../scripts/testdata/inventory/fixture_test.go)
   holds the write until the first authorized GET returns `NoSuchKey`.
2. In the [suite](../../scripts/testdata/inventory/suite_test.go),
   `s3.New` binds `stock` to `snapshots/north.csv` under a random run
   prefix in `inventory-exports`. The [descriptor](../../scripts/testdata/inventory/fixtures/stock.json)
   specifies `text/csv`, 22 bytes, metadata `batch=lot-42` and the SHA-256
   of the [expected CSV](../../scripts/testdata/inventory/fixtures/stock.csv),
   computed independently of the service. Preserve both the LF line endings
   and the final newline. One complete response must satisfy every check.
3. Capture `$.metadata.batch` as `batchId` without another GET. The
   HTTP endpoint uses it in `GET /batches/${batchId}`. Require status 200
   and a JSON body with two items. The existing Godog suite adds a native
   step to check the captured ID. Standalone execution uses the seven
   public steps unchanged.

<a id="comparison"></a>
## Compare the two readers

The [direct implementation](../../scripts/testdata/inventory/direct_test.go)
and the existing Godog suite share the same SDK client configuration,
permissions and application inputs. Each read has 500 ms and a 1 KiB limit.
Both paths allow up to eight attempts over three seconds, 100 ms apart,
retrying only confirmed absence.

| Case | Object GETs | StepPort | Direct SDK comparison |
|---|---:|---|---|
| Delayed export | 2 | Verified CSV and captured batch | Same CSV and lookup |
| Wrong prefix | 1 | Indeterminate read | Access denied |
| Same-length change | 1 | Body mismatch | CSV mismatch |
| Wrong batch | 1 | Metadata mismatch | Batch mismatch |
| Denied read | 1 | Indeterminate read | Access denied |
| Canceled GET | 1 | Context canceled | Context canceled |

Each group of six makes six submissions, six writes, seven object reads
and one public lookup. The standalone success adds one submission, one
write, two reads and one lookup. Each process checks the exact counts,
drains the child, removes only the owned key and verifies the foreign
sentinel. The store checks the SDK reader ID, method and key. It accepts
a separate local writer token. It does not verify AWS signatures or IAM.

Authoring the standalone case took seven feature steps, two endpoint
definitions, three fixture files and one Go binding. The direct path
uses 123 lines of Go including the retry loop and comparisons. The
StepPort test file has 141 lines including the custom step, shared test
matrix and progress and JUnit assertions. Both share the application
and fixture. These counts describe this example only.

Three local runs with Go 1.26.12 on Linux took 4.8, 4.6 and 4.6 seconds
including build and cleanup. Across the six processes, the six Godog
cases summed to 0.24–0.32 s per process and the six direct cases to
0.15–0.19 s. The standalone case took 0.13–0.14 s. The two processes
overlap. These short runs with a local store and a warm build cache
cannot predict production performance.

<a id="troubleshooting"></a>
## Diagnose failures and roll back

- If the build fails, check Go, the C compiler and module access in the
  retained copy. For a binding error, check the prefix and relative key.
  For an indeterminate read, inspect access and scope before retrying.
- Godog v0.16.0 can show a passed JUnit status alongside a failure in a
  longer scenario. After cancellation, later steps can obscure the first
  error. The negative cases end at the S3 comparison. They require a
  failing exit status, the expected progress message and one matching
  JUnit failure. The runner suppresses raw child output. Do not replay
  a submission just to get a second report.
- To leave the trial, discard the temporary module and CLI. In an existing
  consumer, restore the pre-trial features, registration, fixtures and module
  files. Remove the local replacement, restore the v0.8.0 library and CLI
  together and rerun the [HTTP check after rollback](release-notes.md#rollback).
  That version predates S3. Keep the direct SDK check if still needed.
