"""Run the payment acceptance tests against a disposable Playground stack."""

import argparse
import os
from pathlib import Path
import subprocess
import tempfile
import uuid

ROOT = Path(__file__).resolve().parents[1]
PLAYGROUND = "https://github.com/stepport/stepport-playground.git"
REVISION = "02f2fb170cc5d99e35ec44c7051916db2e5698f3"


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


def run(directory):
    project = "stepport-" + uuid.uuid4().hex
    # Local overrides must never redirect this test to a shared environment.
    env = {k: v for k, v in os.environ.items() if not k.startswith("STEPPORT_")}
    env.update(PLAYGROUND_PORT="0", CUSTOMER_PORT="0", BANK_PORT="0",
               PLAYGROUND_TOKEN=uuid.uuid4().hex, BANK_TIMEOUT="500ms")

    def compose(*args, capture=False):
        return subprocess.run(
            ["docker", "compose", "-f", "compose.yaml", "-p", project, *args],
            cwd=directory, env=env, check=True, text=True,
            stdout=subprocess.PIPE if capture else None,
        ).stdout

    try:
        compose("up", "--build", "--wait", "--wait-timeout", "90")
        for service, key in (("playground", "APP_URL"), ("customer", "CUSTOMER_URL"),
                             ("bank", "BANK_URL")):
            address = compose("port", service, "8080", capture=True).strip()
            env[key] = "http://" + address
        subprocess.run(
            ["go", "test", "-count=1", "-race", "-v", "-tags=acceptance", "./acceptance"],
            cwd=ROOT, env=env, check=True,
        )
    finally:
        compose("down", "--volumes", "--rmi", "local")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("clone", type=Path, nargs="?", help="local Playground Git clone")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="stepport-") as directory:
        checkout(directory, args.clone.resolve(strict=True) if args.clone else PLAYGROUND)
        run(directory)
