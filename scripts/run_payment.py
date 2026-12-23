"""Run the payment acceptance tests against a disposable Playground stack."""

import argparse
from collections import Counter
import json
import os
from pathlib import Path
import re
import socket
import subprocess
import sys
import tempfile
import uuid

ROOT = Path(__file__).resolve().parents[1]
PLAYGROUND = "https://github.com/stepport/stepport-playground.git"
REVISION = "4220d2ea71cbbce58b5f55363d85df8b3dcf598f"


def checkout(directory, source, *, revision=REVISION):
    # Fetch committed files only, even when the local clone has pending edits.
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env["GIT_TERMINAL_PROMPT"] = "0"

    def git(*args):
        return subprocess.run(
            ["git", "-c", "credential.helper=", *args], cwd=directory, env=env,
            check=True, text=True, stdout=subprocess.PIPE, timeout=90,
        ).stdout.strip()

    git("init", "--quiet")
    git("fetch", "--depth=1", "--no-tags", source, revision)
    git("checkout", "--quiet", "--detach", "FETCH_HEAD")
    if git("rev-parse", "HEAD") != revision:
        raise RuntimeError("Playground checkout does not match the pinned revision")


def check_contract_fixtures(directory, root=ROOT):
    """Keep offline contract examples in sync with the pinned service."""
    for name in ("payments.json", "examples.json"):
        source = Path(directory, "contracts", name)
        local = root / "acceptance/fixtures/contracts" / name
        if source.read_text(encoding="utf-8") != local.read_text(encoding="utf-8"):
            raise RuntimeError(f"payment contract differs from pinned Playground: {name}")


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


def check_dependency_failures(directory):
    """Exercise independent loopback dependencies in the pinned Playground module."""
    package = Path("internal/payments")
    target = Path(directory).resolve() / package
    source = ROOT / "acceptance/testdata/causal"
    files = ["customer_before_bank_test.go", "bank_body_test.go", "concurrent_test.go"]
    tests = {
        "TestCustomerBeforeBank": ["payment", "detectEarlyCall"],
        "TestBankBodyFailures": ["truncated", "stalled"],
        "TestPendingReplay": [],
    }
    with tempfile.TemporaryDirectory(prefix="stepport-causal-") as temp:
        overlay = Path(temp) / "overlay.json"
        replacements = {str(target / ("stepport_" + name)): str(source / name) for name in files}
        overlay.write_text(json.dumps({"Replace": replacements}), encoding="utf-8")
        result = subprocess.run(
            ["go", "test", "-mod=readonly", "-count=1", "-race", "-json", f"-overlay={overlay}",
             "-run", "^(" + "|".join(tests) + ")$", "./internal/payments"],
            cwd=directory, env={**os.environ, "GOWORK": "off"}, text=True, stdout=subprocess.PIPE,
        )
    expected = list(tests) + [name + "/" + case for name, cases in tests.items() for case in cases]
    if Counter(passed_tests(result)) != Counter(expected):
        raise RuntimeError("missing or repeated dependency check or negative control")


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
    return actual


def replacement_port(busy):
    # Docker publishes on loopback. Keep the first socket bound if the OS
    # selected the failed port, so the second allocation must be different.
    with socket.socket() as first:
        first.bind(("127.0.0.1", 0))
        port = first.getsockname()[1]
        if port != busy:
            return str(port)
        with socket.socket() as second:
            second.bind(("127.0.0.1", 0))
            return str(second.getsockname()[1])


def run_lesson(cli, env):
    """Use the consumer's CLI and the disposable service for the three exercises."""
    exercises = [
        ("P01", ["--tags", "@P01", "features/authorization.feature"]),
        ("P16", ["--tags", "@P16", "features/lifecycle.feature"]),
        ("Retry", ["../examples/payments/retry.feature"]),
    ]
    for action in ("check", "run"):
        for label, selection in exercises:
            print(f"[{label}] stepport {action} {' '.join(selection)}", flush=True)
            subprocess.run([str(cli), action, *selection], cwd=ROOT / "acceptance", env=env, check=True)


def run_pilots(env, root=ROOT):
    # These test-only phrases never enter the public CLI or the payment inventory.
    # The packages share the same providers, so do not overlap their scenarios.
    result = subprocess.run(
        ["go", "test", "-p", "1", "-race", "-count=1", "-json", "-run", "PilotLive$", "./httpmock", "./httpclient"],
        cwd=root, env={**env, "STEPPORT_PILOTS": "1"}, text=True, stdout=subprocess.PIPE,
    )
    completed = [name for name in passed_tests(result) if "/" not in name]
    if sorted(completed) != ["TestAttemptPilotLive", "TestCapturePilotLive", "TestResponsePilotLive"]:
        raise RuntimeError("expected all three HTTP pilots exactly once")


def run(directory, *, lesson=None, pilots=False, root=ROOT, exercise=None):
    project = "stepport-" + uuid.uuid4().hex
    # Local overrides must never redirect this test to a shared environment.
    env = {k: v for k, v in os.environ.items() if not k.startswith("STEPPORT_")}
    env.pop("NOTIFICATION_URL", None)
    env.update(GOWORK="off", NOTIFICATION_PORT="0", PLAYGROUND_PORT="0", CUSTOMER_PORT="0", BANK_PORT="0",
               PLAYGROUND_TOKEN=uuid.uuid4().hex, BANK_TIMEOUT="500ms")

    files = ["-f", "compose.yaml"]
    services = {"playground": "APP_URL", "customer": "CUSTOMER_URL", "bank": "BANK_URL"}

    def compose(*args, capture=False, capture_errors=False):
        result = subprocess.run(
            ["docker", "compose", *files, "-p", project, *args],
            cwd=directory, env=env, text=True,
            stdout=subprocess.PIPE if capture else None,
            stderr=subprocess.PIPE if capture_errors else None,
        )
        if result.stderr:
            sys.stderr.write(result.stderr)
        result.check_returncode()
        return result.stdout

    def service_environment():
        test_env = env.copy()
        for service, key in services.items():
            address = compose("port", service, "8080", capture=True).strip()
            if not address:
                raise RuntimeError(f"missing published port for {service}")
            test_env[key] = "http://" + address
        return test_env

    def test(*selection):
        result = subprocess.run(
            ["go", "test", "-count=1", "-race", "-json", "-tags=acceptance", *selection, "./acceptance"],
            cwd=root, env=service_environment(), text=True, stdout=subprocess.PIPE,
        )
        return passed_tests(result)

    try:
        compose("up", "--build", "--wait", "--wait-timeout", "90")
        if exercise is not None:
            exercise(service_environment())
            return
        if pilots:
            run_pilots(service_environment(), root)
            return
        if lesson is not None:
            run_lesson(lesson, service_environment())
            return
        base = test("-skip", "^TestNotifications$")
        # Recreate the application with delivery enabled only for @needs-notifications.
        # Re-read all ports after Compose applies the overlay.
        files.extend(["-f", "compose.notifications.yaml"])
        services["notification"] = "NOTIFICATION_URL"
        start = ("up", "--no-build", "--wait", "--wait-timeout", "90")
        try:
            compose(*start, capture_errors=True)
        except subprocess.CalledProcessError as error:
            # Only retry the daemon's loopback bind failure for this project's
            # new or recreated endpoint. Never replay completed Go tests.
            conflict = re.search(
                rf"^Error response from daemon: .*on endpoint {re.escape(project)}-(playground|notification)-1 "
                r".*listen tcp4? 127\.0\.0\.1:([0-9]+): bind: address already in use\s*\Z",
                error.stderr or "", re.MULTILINE,
            )
            if not conflict:
                raise
            service, busy = conflict.groups()
            env = {**env, service.upper() + "_PORT": replacement_port(int(busy))}
            print(f"Retrying notification setup once with a new {service} port.", file=sys.stderr)
            # A concurrent bind after we release the socket must still fail.
            compose(*start)
        notifications = test("-run", "^TestNotifications$")
        return check_coverage(base, notifications)
    finally:
        compose("down", "--volumes", "--rmi", "local")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("clone", type=Path, nargs="?", help="local Playground Git clone")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--lesson", type=Path, metavar="CLI",
                      help="run only the payment lesson with the supplied StepPort executable")
    mode.add_argument("--pilots", action="store_true", help="run only the three experimental HTTP comparisons")
    args = parser.parse_args()
    cli = args.lesson.resolve(strict=True) if args.lesson else None
    with tempfile.TemporaryDirectory(prefix="stepport-") as directory:
        checkout(directory, args.clone.resolve(strict=True) if args.clone else PLAYGROUND)
        check_contract_fixtures(directory)
        if cli is None and not args.pilots:
            check_dependency_failures(directory)
        run(directory, lesson=cli, pilots=args.pilots)
