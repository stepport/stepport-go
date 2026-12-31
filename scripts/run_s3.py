"""Check report publication using only HTTP and signed S3 requests."""

import argparse
from collections import Counter
from http.client import HTTPConnection, HTTPException
import json
import os
from pathlib import Path
import re
import secrets
import signal
import subprocess
import tempfile
import time
from typing import NamedTuple

from compose_checks import cancel_run, check_removed
from run_payment import PLAYGROUND, ROOT, check_contract_fixtures, checkout

CUSTOMER = "11111111-1111-4111-8111-111111111111"


class Suite(NamedTuple):
    test: str
    cases: tuple[str, ...]
    payments: tuple[int, ...]


REPORTS = Suite(
    "TestS3Reports",
    ("P99", "P100", "P101", "P103", "P104", "P102", "neighbor", "present", "denied", "wrong-bucket", "invalid-binding",
     "transport", "wait-missing", "wait-wrong", "wait-denied",
     "valid", "reordered", "stale-id", "wrong-count", "truncated", "content-type",
     "missing-metadata", "changed-metadata"),
    (1250, 9999),
)
DELAYED = Suite(
    "TestS3Delayed",
    ("P105", "stale-id", "recomputed-count", "unrelated", "missing", "cancelled"),
    (1250, 9999, 2000),
)


def environments():
    if any(k.startswith(("PLAYGROUND_S3_", "S3_")) or k in ("AWS_ENDPOINT_URL", "AWS_ENDPOINT_URL_S3")
           for k in os.environ):
        raise ValueError("Remove S3 profile settings and endpoint overrides before running")
    base = {k: v for k, v in os.environ.items()
            if not k.startswith(("COMPOSE_", "PLAYGROUND_", "AWS_", "STEPPORT_", "S3_"))
            and k not in ("APP_URL", "BANK_TIMEOUT", "CUSTOMER_PORT", "BANK_PORT")}
    token, prefix = secrets.token_hex(32), f"runs/{secrets.token_hex(16)}/"
    stack = dict(base, COMPOSE_DISABLE_ENV_FILE="1", PLAYGROUND_PORT="0", CUSTOMER_PORT="0", BANK_PORT="0", BANK_TIMEOUT="2s",
                 PLAYGROUND_TOKEN=token, PLAYGROUND_S3_PREFIX=prefix, PLAYGROUND_S3_WRITER_SECRET=secrets.token_hex(32))
    tests = dict(base, GOWORK="off", PLAYGROUND_TOKEN=token, S3_PREFIX=prefix)
    for role in ("READER", "SETUP", "CLEANUP"):
        key = f"S3_{role}_SECRET"
        tests[key] = stack["PLAYGROUND_" + key] = secrets.token_hex(32)
    return stack, tests


def port(compose, service, internal="8080"):
    address = compose("port", service, internal).strip()
    match = re.fullmatch(r"127\.0\.0\.1:([1-9][0-9]{0,4})", address)
    if not match or int(match[1]) > 65535:
        raise RuntimeError("expected one published loopback port")
    return int(match[1])


def probe(number, path, status):
    # HTTPConnection uses neither ambient proxies nor automatic redirects.
    conn = HTTPConnection("127.0.0.1", number, timeout=2)
    try:
        conn.request("GET", path)
        with conn.getresponse() as response:
            body = response.read(65537)
            if response.status != status or len(body) > 65536:
                raise RuntimeError("unexpected fixture response")
            return body
    except (OSError, HTTPException):
        raise RuntimeError("fixture unavailable") from None
    finally:
        conn.close()


def unique_fields(pairs):
    fields = dict(pairs)
    if len(fields) != len(pairs):
        raise ValueError("ambiguous JSON fields")
    return fields


def payment_calls(port, bank, amounts):
    journal = json.loads(probe(port, "/__admin/requests", 200), object_pairs_hook=unique_fields)
    events, total = journal["requests"], journal["meta"]["total"]
    if (journal.get("requestJournalDisabled", False) is not False or not isinstance(events, list)
            or type(total) is not int or total != len(events) or total != len(amounts)):
        raise ValueError("incomplete journal")
    traces, ids = [], set()
    # WireMock lists the newest event first. Inspect all calls, including unmatched ones.
    for event, amount in zip(reversed(events), amounts):
        if (not event["id"] or event["id"] in ids or event["wasMatched"] is not True or not event["stubMapping"]["id"]
                or event["responseDefinition"]["status"] != 200 or event["response"]["status"] != 200):
            raise ValueError("unexpected payment event")
        ids.add(event["id"])
        request = event["request"]
        headers = unique_fields([(k.lower(), v) for k, v in request["headers"].items()])
        trace = headers["x-correlation-id"]
        if ("authorization" in headers or "idempotency-key" in headers or trace in traces
                or not re.fullmatch("[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}", trace)):
            raise ValueError("unexpected payment headers")
        traces.append(trace)
        if bank:
            body = json.loads(request["body"], object_pairs_hook=unique_fields)
            if (request["method"] != "POST" or request["url"] != "/authorizations"
                    or headers["content-type"] != "application/json"
                    or body != {"customerId": CUSTOMER, "amount": amount, "currency": "BRL"}
                    or type(body["amount"]) is not int):
                raise ValueError("unexpected authorization")
        elif request["method"] != "GET" or request["url"] != "/customers/" + CUSTOMER or request.get("body"):
            raise ValueError("unexpected customer lookup")
    return traces


def check_journals(ports, amounts=()):
    customer, bank = ports
    try:
        if payment_calls(customer, False, amounts) == payment_calls(bank, True, amounts):
            return
    except (AttributeError, KeyError, TypeError, ValueError):
        pass
    raise RuntimeError(f"expected {len(amounts)} correlated payments in both request journals")


def verify_tests(result, suite):
    """Do not forward SDK diagnostics, test output or Compose configuration."""
    expected = Counter([suite.test, *(suite.test + "/" + name for name in suite.cases)])
    passed = Counter()
    for line in result.stdout.splitlines():
        try:
            event = json.loads(line)
            action = event["Action"]
        except (ValueError, TypeError, KeyError):
            raise RuntimeError("invalid S3 test output") from None
        name = event.get("Test")
        if name is not None and not isinstance(name, str):
            raise RuntimeError("invalid S3 test name")
        if action in ("skip", "fail"):
            label = name if name in expected else "package"
            raise RuntimeError(f"failed or skipped S3 check: {label}")
        if action == "pass" and name:
            passed[name] += 1
    if result.returncode or passed != expected:
        raise RuntimeError("missing, repeated or unsuccessful S3 checks")


def run_project(directory, suite):
    started = time.monotonic()
    stack, tests = environments()
    project = "stepport-s3-" + secrets.token_hex(16)
    print(f"Starting disposable project {project}", flush=True)

    def compose(*args, timeout=30):
        command = ["docker", "compose", "-p", project, "-f", "compose.yaml", "-f", "compose.s3.yaml"]
        try:
            result = subprocess.run([*command, *args], cwd=directory, env=stack, text=True,
                                    timeout=timeout, capture_output=True)
        except subprocess.TimeoutExpired:
            raise TimeoutError(f"Compose {args[0]} exceeded its deadline") from None
        if result.returncode:
            raise RuntimeError(f"Compose {args[0]} failed")
        return result.stdout

    try:
        compose("up", "--build", "--wait", "--wait-timeout", "120", timeout=420)
        app, store = port(compose, "playground"), port(compose, "s3", "9000")
        probe(app, "/health", 200)
        probe(store, "/health", 204)
        journals = (port(compose, "customer"), port(compose, "bank"))
        check_journals(journals)
        tests.update(APP_URL=f"http://127.0.0.1:{app}", S3_ENDPOINT=f"http://127.0.0.1:{store}")
        try:
            result = subprocess.run(
                ["go", "test", "-race", "-count=1", "-json", "-tags=acceptance", "-timeout=60s",
                 "-run", f"^{suite.test}$", "./acceptance/s3"],
                cwd=ROOT, env=tests, text=True, capture_output=True, timeout=240,
            )
        except subprocess.TimeoutExpired:
            raise TimeoutError("S3 tests exceeded their deadline") from None
        verify_tests(result, suite)
        check_journals(journals, suite.payments)
    finally:
        previous = signal.pthread_sigmask(signal.SIG_BLOCK, {signal.SIGINT, signal.SIGTERM})
        try:
            compose("down", "--volumes", "--rmi", "local", timeout=90)
            check_removed(project, stack)
        finally:
            signal.pthread_sigmask(signal.SIG_SETMASK, previous)
    print(f"Verified {suite.test} ({len(suite.cases)} cases, {len(suite.payments)} payments) "
          f"and project removal in {time.monotonic() - started:.2f}s.", flush=True)


def run(directory):
    check_contract_fixtures(directory)
    # P105 must start with an empty collection, independent of P102.
    run_project(directory, REPORTS)
    run_project(directory, DELAYED)


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, cancel_run)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("clone", type=Path, nargs="?", help="local Playground Git clone")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="stepport-s3-") as temp:
        checkout(temp, args.clone.resolve(strict=True) if args.clone else PLAYGROUND)
        run(Path(temp))
