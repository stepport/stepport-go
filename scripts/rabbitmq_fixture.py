"""Inputs shared by both live RabbitMQ runners."""

import subprocess

BROKER = "rabbitmq:4.4.2-alpine@sha256:7238c0fb55d0f18f338b675113e8d09222a2bf9749cd3bccc74e88a8fae99151"


def cancel_run(signum, frame):
    raise KeyboardInterrupt


def check_removed(project, env):
    """Check only resources labelled with this random Compose project."""
    for kind in ("container", "network", "volume"):
        command = ["docker", kind, "ls", "--quiet", "--filter", "label=com.docker.compose.project=" + project]
        if kind == "container":
            command.append("--all")
        try:
            result = subprocess.run(command, env=env, capture_output=True, timeout=15)
        except subprocess.TimeoutExpired:
            raise RuntimeError("RabbitMQ cleanup check timed out") from None
        if result.returncode or result.stdout.strip():
            raise RuntimeError(f"could not verify RabbitMQ project {kind} removal")
