"""Verify authorization counts, replay and mandatory returns in isolated RabbitMQ projects."""

import argparse
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import sys
import tempfile

from run_payment import PLAYGROUND, ROOT, check_contract_fixtures, checkout, passed_tests

BROKER = "rabbitmq:4.4.2-alpine@sha256:7238c0fb55d0f18f338b675113e8d09222a2bf9749cd3bccc74e88a8fae99151"
PREFIX = "PLAYGROUND_RABBITMQ_"
ROLES = ("APP", "OBSERVER", "REFERENCE", "COMMAND", "PROVISIONER")


def verify_inputs(directory, root=ROOT):
    check_contract_fixtures(directory, root)
    dockerfile = (directory / "rabbitmq/Dockerfile").read_text(encoding="utf-8")
    if dockerfile.splitlines()[0] != "FROM " + BROKER:
        raise RuntimeError("unexpected RabbitMQ image")
    remote = json.loads((directory / "contracts/rabbitmq-examples.json").read_bytes())
    local = json.loads((root / "spec/rabbitmq-review.json").read_bytes())
    if remote["protocol"] != local["protocol"] or remote["authorization"] != local["messages"]["authorization"]:
        raise RuntimeError("authorization contract differs from pinned Playground")


def run_project(directory, *, reference):
    run_id = secrets.token_hex(16)
    project = "stepport-rabbit-" + secrets.token_hex(16)
    env = {k: v for k, v in os.environ.items()
           if not k.startswith(("STEPPORT_", "PLAYGROUND_", "COMPOSE_", "RABBITMQ_", "AMQP_", "REDIS_", "POSTGRES_"))
           and k not in ("APP_URL", "CUSTOMER_URL", "BANK_URL", "NOTIFICATION_URL")}
    token = env["PLAYGROUND_TOKEN"] = secrets.token_hex(24)
    stack = dict(env, PLAYGROUND_PORT="0", CUSTOMER_PORT="0", BANK_PORT="0", RABBITMQ_PORT="0", BANK_TIMEOUT="2s")
    stack[PREFIX + "RUN_ID"] = run_id
    stack[PREFIX + "REFERENCE"] = "on" if reference else "off"
    passwords = {role: secrets.token_hex(32) for role in ROLES}
    for role, password in passwords.items():
        stack[PREFIX + role + "_PASSWORD"] = password

    def invoke(command, cwd, environment, timeout):
        try:
            return subprocess.run(command, cwd=cwd, env=environment, capture_output=True, text=True, timeout=timeout)
        except subprocess.TimeoutExpired as error:
            error.output = error.stderr = None
            raise

    def compose(*args, timeout=30):
        result = invoke(["docker", "compose", "-p", project, "-f", "compose.yaml",
                         "-f", "compose.rabbitmq.yaml", *args], directory, stack, timeout)
        # Never print Compose output. Diagnostics and logs can include credentials.
        if result.returncode:
            raise RuntimeError(f"RabbitMQ Compose {args[0]} failed with status {result.returncode}")
        return result.stdout

    def address(service, port="8080"):
        value = compose("port", service, port).strip()
        if not re.fullmatch(r"127\.0\.0\.1:[1-9][0-9]{0,4}", value) or int(value.split(":")[1]) > 65535:
            raise RuntimeError(f"expected one published loopback port for {service}")
        return value

    def test(package, name, cases, settings):
        result = invoke(["go", "test", "-count=1", "-race", "-json", "-tags=acceptance", "-timeout=75s",
                         "-run", f"^{name}$", "./" + package], ROOT, settings, 240)
        output = result.stdout + result.stderr
        if any(secret in output for secret in [token, run_id, "amqp://", *passwords.values()]):
            raise RuntimeError("sensitive output from RabbitMQ tests")
        result.stdout = re.sub(r"127\.0\.0\.1:[0-9]+", "[redacted]", result.stdout)
        result.stderr = re.sub(r"127\.0\.0\.1:[0-9]+", "[redacted]", result.stderr)
        sys.stderr.write(result.stderr)
        actual = passed_tests(result)
        if sorted(actual) != sorted([name] + [name + "/" + case for case in cases]):
            raise RuntimeError(f"expected each {name} case exactly once")

    try:
        compose("up", "--build", "--wait", "--wait-timeout", "120", timeout=360)
        if reference:
            broker = address("rabbitmq", "5672")
            for role in ("APP", "OBSERVER", "REFERENCE"):
                env[f"RABBITMQ_{role}_URL"] = f"amqp://{role.lower()}:{passwords[role]}@{broker}/run-{run_id}"
            test("rabbitmq", "TestIndependentBroker", [], env)
        env.update(APP_URL="http://" + address("playground"), CUSTOMER_URL="http://" + address("customer"),
                   BANK_URL="http://" + address("bank"))
        if reference:
            # The replay cases compare each reference copy. Run before the
            # synthetic routing controls, which leave reference traffic.
            test("acceptance/rabbitmq", "TestReplay",
                 ["P87", "P88", "P89", "P90", "P91", "missing", "unrelated",
                  "duplicate", "changed", "ambiguous"], env)
            test("acceptance/rabbitmq", "TestPaymentEvents",
                 ["P86", "wrongRoute", "wrongTrace", "wrongPayload", "notReady", "late"], env)
        else:
            # No AMQP credentials are passed to this HTTP-only check.
            test("acceptance/rabbitmq", "TestNoBinding", [], env)
            logs = compose("logs", "--no-color", "playground")
            if re.findall(r"rabbitmq authorization payment_id=[0-9a-f-]{36} outcome=(\w+)", logs) != ["unroutable"]:
                raise RuntimeError("expected one unroutable payment without any test binding")
    finally:
        compose("down", "--volumes", "--rmi", "local", timeout=100)
        if compose("ps", "--all", "--quiet").strip():
            raise RuntimeError("RabbitMQ project still has containers")


def run(directory):
    verify_inputs(directory)
    run_project(directory, reference=True)
    run_project(directory, reference=False)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("clone", type=Path, nargs="?", help="local Playground Git clone")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="stepport-rabbitmq-") as temp:
        checkout(temp, args.clone.resolve(strict=True) if args.clone else PLAYGROUND)
        run(Path(temp))
