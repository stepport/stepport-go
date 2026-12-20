"""Run payment replay and history acceptance on a disposable PostgreSQL stack."""

import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import uuid

from run_payment import PLAYGROUND, ROOT, checkout, passed_tests


def run(directory):
    project = "stepport-postgres-" + uuid.uuid4().hex
    # Ignore local configuration that could redirect the test to a shared service.
    env = {k: v for k, v in os.environ.items()
           if not k.startswith(("STEPPORT_", "PG", "POSTGRES_", "PLAYGROUND_", "COMPOSE_", "REDIS_"))
           and k not in ("APP_URL", "BANK_URL", "CUSTOMER_URL", "NOTIFICATION_URL", "REDISCLI_AUTH")}
    env["PLAYGROUND_TOKEN"] = uuid.uuid4().hex
    stack = dict(env, PLAYGROUND_PORT="0", CUSTOMER_PORT="0", BANK_PORT="0", BANK_TIMEOUT="500ms",
                 PLAYGROUND_DB_PASSWORD=uuid.uuid4().hex, PLAYGROUND_WRITER_PASSWORD=uuid.uuid4().hex,
                 PLAYGROUND_READER_PASSWORD=uuid.uuid4().hex)
    # Only this stack needs a database port. Keep it on loopback, like the HTTP ports.
    override = json.dumps({"services": {"postgres": {"ports": ["127.0.0.1:0:5432"]}}})
    secrets = [stack[key] for key in ("PLAYGROUND_TOKEN", "PLAYGROUND_DB_PASSWORD",
                                     "PLAYGROUND_READER_PASSWORD", "PLAYGROUND_WRITER_PASSWORD")]

    def redact(text):
        for secret in secrets:
            text = text.replace(secret, "[redacted]")
        return re.sub(r"127\.0\.0\.1:[0-9]+", "[redacted]", text)

    def execute(args, cwd, variables, timeout, stdin=None):
        try:
            result = subprocess.run(args, cwd=cwd, env=variables, text=True, input=stdin,
                                    timeout=timeout, capture_output=True)
        except subprocess.TimeoutExpired as error:
            error.output = error.stderr = None
            raise
        # Keep the published ports only for address validation and connection setup.
        if result.returncode or "port" not in args:
            result.stdout = redact(result.stdout)
        result.stderr = redact(result.stderr)
        sys.stderr.write(result.stderr)
        return result

    def compose(*args, timeout=10):
        result = execute(
            ["docker", "compose", "-p", project, "-f", "compose.yaml", "-f", "compose.postgresql.yaml",
             "-f", "-", *args],
            directory, stack, timeout, override,
        )
        result.check_returncode()
        return result.stdout

    def address(service, port="8080"):
        value = compose("port", service, port).strip()
        if not re.fullmatch(r"127\.0\.0\.1:[1-9][0-9]{0,4}", value) or int(value.split(":")[1]) > 65535:
            raise RuntimeError(f"expected one published loopback port for {service}")
        return value

    try:
        compose("up", "--build", "--wait", "--wait-timeout", "90", timeout=300)
        db = address("postgres", "5432") + "/payments?sslmode=disable"
        reader = "postgres://payment_reader:" + stack["PLAYGROUND_READER_PASSWORD"] + "@" + db
        admin = "postgres://postgres:" + stack["PLAYGROUND_DB_PASSWORD"] + "@" + db
        secrets[:0] = [reader, admin]
        env.update(APP_URL="http://" + address("playground"), CUSTOMER_URL="http://" + address("customer"),
                   BANK_URL="http://" + address("bank"), POSTGRES_READER_URL=reader, POSTGRES_ADMIN_URL=admin)
        result = execute(
            ["go", "test", "-count=1", "-race", "-json", "-tags=acceptance", "-timeout=60s",
             "-run", "^TestPostgreSQL(Payment|History|Wait)$", "./acceptance/postgresql"],
            ROOT, env, 180,
        )
        suites = {
            "TestPostgreSQLWait": ("P85", "delayed", "timeout", "cancelled"),
            "TestPostgreSQLPayment": ("P30", "missing", "duplicate", "mismatch"),
            "TestPostgreSQLHistory": ("P82", "P83", "missing", "extra", "swapped", "altered",
                                      "lostMultiplicity", "null", "wrongType", "emptyType", "denied", "interrupted"),
        }
        expected = list(suites) + [f"{name}/{case}" for name, cases in suites.items() for case in cases]
        if sorted(passed_tests(result)) != sorted(expected):
            raise RuntimeError("expected every PostgreSQL scenario and failure case to run exactly once")
    finally:
        compose("down", "--volumes", "--rmi", "local", timeout=90)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("clone", type=Path, nargs="?", help="local Playground Git clone")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="stepport-postgres-") as directory:
        checkout(directory, args.clone.resolve(strict=True) if args.clone else PLAYGROUND)
        run(directory)
