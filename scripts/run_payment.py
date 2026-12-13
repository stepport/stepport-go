"""Run the payment acceptance tests against a disposable Playground stack."""

import argparse
from collections import Counter
import json
import os
from pathlib import Path
import subprocess
import tempfile
import uuid

ROOT = Path(__file__).resolve().parents[1]
PLAYGROUND = "https://github.com/stepport/stepport-playground.git"
REVISION = "f2738779986140762c87f18410f1fc26f1a4fb38"


def checkout(directory, source):
    # Fetch committed files only, even when the local clone has pending edits.
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env["GIT_TERMINAL_PROMPT"] = "0"

    def git(*args):
        return subprocess.run(
            ["git", "-c", "credential.helper=", *args], cwd=directory, env=env,
            check=True, text=True, stdout=subprocess.PIPE,
        ).stdout.strip()

    git("init", "--quiet")
    git("fetch", "--depth=1", "--no-tags", source, REVISION)
    git("checkout", "--quiet", "--detach", "FETCH_HEAD")
    if git("rev-parse", "HEAD") != REVISION:
        raise RuntimeError("Playground checkout does not match the pinned revision")


def passed_tests(result):
    """Keep the Go log readable and count only completed tests."""
    passed, skipped = [], []
    for line in result.stdout.splitlines():
        event = json.loads(line)
        if "Output" in event:
            print(event["Output"], end="")
        if event["Action"] == "pass" and "Test" in event:
            passed.append(event["Test"])
        if event["Action"] == "skip":
            skipped.append(event.get("Test", "package"))
    result.check_returncode()
    if skipped:
        raise RuntimeError(f"unexpected acceptance skips: {skipped}")
    return passed


def check_coverage(base, notifications):
    """Match actual executions against Godog's inventory, including the P01 replay."""
    expected, actual = Counter(), Counter()
    for stage, tests in (("base", base), ("notifications", notifications)):
        for test in tests:
            suite, _, name = test.partition("/")
            if suite == "TestPaymentInventory" and name:
                expected[name] += 1
            elif name.startswith("@P"):
                # Go appends a numeric suffix to repeated subtest names.
                actual[stage + "/" + name.partition("#")[0]] += 1
    if not expected:
        raise RuntimeError("missing payment scenario inventory")
    expected["base/@P01"] += 1
    if actual != expected:
        raise RuntimeError(f"scenario coverage mismatch: missing {expected - actual}, extra {actual - expected}")
    print(f"Verified {len(expected)} scenarios across {actual.total()} executions, including the P01 replay.")


def run(directory):
    project = "stepport-" + uuid.uuid4().hex
    # Local overrides must never redirect this test to a shared environment.
    env = {k: v for k, v in os.environ.items() if not k.startswith("STEPPORT_")}
    env.pop("NOTIFICATION_URL", None)
    env.update(NOTIFICATION_PORT="0", PLAYGROUND_PORT="0", CUSTOMER_PORT="0", BANK_PORT="0",
               PLAYGROUND_TOKEN=uuid.uuid4().hex, BANK_TIMEOUT="500ms")

    files = ["-f", "compose.yaml"]
    services = {"playground": "APP_URL", "customer": "CUSTOMER_URL", "bank": "BANK_URL"}

    def compose(*args, capture=False):
        return subprocess.run(
            ["docker", "compose", *files, "-p", project, *args],
            cwd=directory, env=env, check=True, text=True,
            stdout=subprocess.PIPE if capture else None,
        ).stdout

    def test(*selection):
        test_env = env.copy()
        for service, key in services.items():
            address = compose("port", service, "8080", capture=True).strip()
            if not address:
                raise RuntimeError(f"missing published port for {service}")
            test_env[key] = "http://" + address
        result = subprocess.run(
            ["go", "test", "-count=1", "-race", "-json", "-tags=acceptance", *selection, "./acceptance"],
            cwd=ROOT, env=test_env, text=True, stdout=subprocess.PIPE,
        )
        return passed_tests(result)

    try:
        compose("up", "--build", "--wait", "--wait-timeout", "90")
        base = test("-skip", "^TestNotifications$")
        # Recreate the application with delivery enabled only for P14/P15.
        # Re-read all ports after Compose applies the overlay.
        files.extend(["-f", "compose.notifications.yaml"])
        services["notification"] = "NOTIFICATION_URL"
        compose("up", "--no-build", "--wait", "--wait-timeout", "90")
        notifications = test("-run", "^TestNotifications$")
        check_coverage(base, notifications)
    finally:
        compose("down", "--volumes", "--rmi", "local")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("clone", type=Path, nargs="?", help="local Playground Git clone")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="stepport-") as directory:
        checkout(directory, args.clone.resolve(strict=True) if args.clone else PLAYGROUND)
        run(directory)
