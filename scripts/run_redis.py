"""Run the opt-in payment replay test on a disposable Redis primary."""

import argparse
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import sys
import tempfile
import uuid

from run_payment import PLAYGROUND, ROOT, checkout, passed_tests


def run(directory):
    project = "stepport-redis-" + uuid.uuid4().hex
    # A local override must never select a shared service or namespace.
    env = {k: v for k, v in os.environ.items()
           if not k.startswith(("STEPPORT_", "PLAYGROUND_", "COMPOSE_", "REDIS_", "POSTGRES_", "PG"))
           and k not in ("APP_URL", "BANK_URL", "CUSTOMER_URL", "NOTIFICATION_URL", "REDISCLI_AUTH")}
    env["PLAYGROUND_TOKEN"] = secrets.token_hex(24)
    stack = dict(env, PLAYGROUND_PORT="0", CUSTOMER_PORT="0", BANK_PORT="0", BANK_TIMEOUT="2s",
                 PLAYGROUND_REDIS_RUN_ID=str(uuid.uuid4()),
                 PLAYGROUND_REDIS_WRITER_PASSWORD=secrets.token_hex(24),
                 PLAYGROUND_REDIS_READER_PASSWORD=secrets.token_hex(24),
                 PLAYGROUND_REDIS_FIXTURE_PASSWORD=secrets.token_hex(24))
    # Publish the primary only for this test project.
    override = json.dumps({"services": {"redis": {"ports": ["127.0.0.1:0:6379"]}}})

    def redact(text):
        for key, value in stack.items():
            if key.startswith("PLAYGROUND_REDIS_") or key == "PLAYGROUND_TOKEN":
                text = text.replace(value, "[redacted]")
        return re.sub(r"127\.0\.0\.1:[0-9]+", "[redacted]", text)

    def compose(*args, timeout=10):
        result = subprocess.run(
            ["docker", "compose", "-p", project, "-f", "compose.yaml", "-f", "compose.redis.yaml",
             "-f", "-", *args],
            cwd=directory, env=stack, text=True, input=override, timeout=timeout, capture_output=True,
        )
        result.stderr = redact(result.stderr)
        sys.stderr.write(result.stderr)
        if result.returncode:
            result.stdout = redact(result.stdout)
            result.check_returncode()
        return result.stdout

    def address(service, port="8080"):
        value = compose("port", service, port).strip()
        if not re.fullmatch(r"127\.0\.0\.1:[1-9][0-9]{0,4}", value) or int(value.split(":")[1]) > 65535:
            raise RuntimeError(f"expected one published loopback port for {service}")
        return value

    try:
        compose("up", "--build", "--wait", "--wait-timeout", "90", timeout=300)
        # The service alone uses the writer. The Go harness controls test data
        # with the fixture account and passes only the reader to the extension.
        env.update(APP_URL="http://" + address("playground"), CUSTOMER_URL="http://" + address("customer"),
                   BANK_URL="http://" + address("bank"), REDIS_ADDR=address("redis", "6379"),
                   REDIS_RUN_ID=stack["PLAYGROUND_REDIS_RUN_ID"],
                   REDIS_READER_PASSWORD=stack["PLAYGROUND_REDIS_READER_PASSWORD"],
                   REDIS_FIXTURE_PASSWORD=stack["PLAYGROUND_REDIS_FIXTURE_PASSWORD"])
        result = subprocess.run(
            ["go", "test", "-count=1", "-race", "-json", "-tags=acceptance", "-timeout=60s",
             "-run", "^TestRedisPayment$", "./acceptance/redis"],
            cwd=ROOT, env=env, text=True, timeout=180, capture_output=True,
        )
        result.stdout, result.stderr = redact(result.stdout), redact(result.stderr)
        sys.stderr.write(result.stderr)
        cases = ("P31", "missing", "mismatch", "persistent", "changedExpiry", "lost")
        expected = ["TestRedisPayment"] + [f"TestRedisPayment/{case}" for case in cases]
        if sorted(passed_tests(result)) != sorted(expected):
            raise RuntimeError("expected P31 and each Redis failure case to run exactly once")
    finally:
        compose("down", "--volumes", "--rmi", "local", timeout=90)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("clone", type=Path, nargs="?", help="local Playground Git clone")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="stepport-redis-") as directory:
        checkout(directory, args.clone.resolve(strict=True) if args.clone else PLAYGROUND)
        run(directory)
