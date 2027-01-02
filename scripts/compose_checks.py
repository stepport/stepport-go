"""Cancellation and teardown checks for disposable Compose projects."""

import subprocess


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
            raise RuntimeError("Compose cleanup check timed out") from None
        if result.returncode or result.stdout.strip():
            raise RuntimeError(f"could not verify Compose project {kind} removal")
