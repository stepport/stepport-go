"""Verify the inventory export in two concurrent, isolated Go consumers."""

from concurrent.futures import ThreadPoolExecutor
from datetime import datetime
import json
import math
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time

from check_consumer import MODULE, ROOT, snippet_export

CASES = ("standalone", "existing", "prefix", "corrupt", "metadata", "denied", "cancel",
         "direct", "directPrefix", "directCorrupt", "directMetadata", "directDenied", "directCancel")


def invoke(command, directory, env, label, *, timeout=180, check=True):
    try:
        result = subprocess.run(command, cwd=directory, env=env, capture_output=True, text=True, timeout=timeout)
    except subprocess.TimeoutExpired:
        raise RuntimeError(f"{label} timed out") from None
    if check and result.returncode:
        # The Go tool and client diagnostics can contain paths, URLs or credentials.
        raise RuntimeError(f"{label} failed with exit {result.returncode}")
    return result


def prepare(directory, env):
    shutil.copytree(ROOT / "scripts/testdata/inventory", directory)
    cli = directory.parent / "stepport"
    invoke(["go", "build", "-o", cli, "./cmd/stepport"], ROOT, env, "CLI build")
    invoke(["go", "mod", "init", "example.test/inventory"], directory, env, "module creation")
    offline = dict(env, INVENTORY_URL="http://127.0.0.1:1")
    flags = ["--catalogue", "s3"]
    steps = invoke([cli, "steps", *flags, "--family", "objects"], directory, offline, "discovery")
    export = invoke([cli, "snippets", *flags, "--guided"], directory, offline, "completion export")
    snippets = snippet_export(export.stdout)
    for name in ("present", "absent", "match", "waitMatch", "capture"):
        key = "s3." + name
        if key not in steps.stdout or snippets.get(key, {}).get("prefix") != ["sp-s3-" + name, "sp-objects-" + name]:
            raise RuntimeError("missing S3 discovery or completion")
    (directory.parent / "inventory.code-snippets").write_text(export.stdout, encoding="utf-8")
    check = invoke([cli, "check", "--strict", *flags], directory, offline, "strict check")
    if (check.stdout != "Checked 1 scenario, 7 steps.\n" or
            any(f"s3.{name}: deferred:" not in check.stderr for name in ("waitMatch", "capture"))):
        raise RuntimeError("incomplete offline inventory check")
    # Build only after checking the feature without an application or registered reader.
    for args in (["mod", "edit", f"-require={MODULE}@v0.0.0", f"-replace={MODULE}={ROOT}"],
                 ["mod", "tidy"], ["mod", "verify"], ["vet", "./..."],
                 ["build", "-o", env["INVENTORY_APP"], "./app"],
                 ["test", "-c", "-race", "-o", directory.parent / "trial", "."]):
        invoke(["go", *args], directory, env, "inventory " + args[0])


def verify(result):
    expected = {"TestInventory", *("TestInventory/" + case for case in CASES)}
    elapsed = {}
    started = ended = None
    complete = False
    for line in result.stdout.splitlines():
        try:
            event = json.loads(line)
            name = event.get("Test")
            action = event["Action"]
            if complete or ("Test" in event and name not in expected):
                raise RuntimeError("unexpected inventory test result")
            if action in ("fail", "skip"):
                case = name if name in expected else "unknown"
                raise RuntimeError(f"failed or skipped inventory test {case}")
            if action not in ("start", "run", "output", "pass"):
                raise RuntimeError("unexpected inventory test action")
            if name == "TestInventory" and action == "run":
                if started:
                    raise RuntimeError("duplicate inventory run")
                started = datetime.fromisoformat(event["Time"])
            if action == "pass":
                if name is None:
                    complete = True
                    continue
                if name in elapsed or not started or ended:
                    raise RuntimeError("unexpected inventory case")
                seconds = event["Elapsed"]
                if not math.isfinite(seconds) or seconds < 0:
                    raise RuntimeError("invalid inventory duration")
                elapsed[name] = seconds
                if name == "TestInventory":
                    ended = datetime.fromisoformat(event["Time"])
        except (ValueError, KeyError, TypeError, AttributeError):
            raise RuntimeError("invalid inventory test result") from None
    if result.returncode or not complete or elapsed.keys() != expected or not ended or ended <= started:
        raise RuntimeError("incomplete inventory run")
    return started, ended, elapsed


def check_overlap(reports):
    if max(begin for begin, _, _ in reports) >= min(end for _, end, _ in reports):
        raise RuntimeError("inventory trials did not overlap")


def run():
    start = time.monotonic()
    env = {k: v for k, v in os.environ.items() if not k.startswith(
        ("STEPPORT_", "PLAYGROUND_", "AWS_", "S3_", "INVENTORY_"))}
    with tempfile.TemporaryDirectory(prefix="stepport-inventory-") as temp:
        directory = Path(temp) / "consumer"
        env.update(GOWORK="off", INVENTORY_APP=str(Path(temp) / "inventory"),
                   AWS_CONFIG_FILE=os.devnull, AWS_SHARED_CREDENTIALS_FILE=os.devnull,
                   AWS_EC2_METADATA_DISABLED="true")
        prepare(directory, env)

        def trial():
            command = ["go", "tool", "test2json", "-t", Path(temp) / "trial",
                       "-test.v=test2json", "-test.timeout=45s"]
            return verify(invoke(command, directory, env, "inventory trial", timeout=60, check=False))

        with ThreadPoolExecutor(max_workers=2) as pool:
            futures = [pool.submit(trial) for _ in range(2)]
            reports = [future.result() for future in futures]
        check_overlap(reports)
        for index, (_, _, elapsed) in enumerate(reports, 1):
            durations = [elapsed["TestInventory/" + case] for case in CASES]
            print(f"Scope {index} passed {len(CASES)} cases. Standalone {durations[0]:.2f}s, "
                  f"six Godog trials {sum(durations[1:7]):.2f}s, six direct trials {sum(durations[7:]):.2f}s.")
    print(f"Verified concurrent inventory exports and cleanup in {time.monotonic() - start:.1f}s.")


if __name__ == "__main__":
    run()
