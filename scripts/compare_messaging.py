"""Compare the checkout and the local v0.7.0 Git tag without Docker or a broker."""

from http.server import HTTPServer
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
import threading
from xml.etree import ElementTree

from check_consumer import HealthHandler, ROOT, check_report, go, require


BASELINE = "81f4cebcea5b3ffc4d541f1685d1c303df33a3ee"


def extract_release(directory):
    # Refuse a moved tag before building anything from the archive.
    env = dict(os.environ, GIT_NO_LAZY_FETCH="1", GIT_NO_REPLACE_OBJECTS="1")
    with tempfile.TemporaryFile() as stream:
        result = subprocess.run(["git", "archive", "--format=tar", "refs/tags/v0.7.0^{commit}"],
                                cwd=ROOT, env=env, stdout=stream, timeout=60)
        require(result.returncode == 0, "use a clone with the v0.7.0 tag")
        stream.seek(0)
        with tarfile.open(fileobj=stream) as archive:
            require(archive.pax_headers.get("comment") == BASELINE, "unexpected v0.7.0 commit")
            archive.extractall(directory, filter="data")


def compare_sources(release):
    # Compare the complete earlier features and grammar, including intentional
    # failures. Additional providers have their own directories and grammar.
    for folder in ("features", "redis/features", "postgresql/features"):
        path = Path("acceptance") / folder
        before = {p.relative_to(release): p.read_bytes() for p in (release / path).rglob("*.feature")}
        after = {p.relative_to(ROOT): p.read_bytes() for p in (ROOT / path).rglob("*.feature")}
        require(before and before == after, f"review changes to v0.7.0 {folder}")
    for name in ("steps", "step-cases", "redis", "postgresql", "diagnostics"):
        path = Path("spec") / (name + ".json")
        require(json.loads((release / path).read_bytes()) == json.loads((ROOT / path).read_bytes()),
                f"review changes to the v0.7.0 {name} contract")


def run_cli(binary, args, cwd, env, expected=0):
    result = subprocess.run([binary, *args], cwd=cwd, env=env, capture_output=True,
                            text=True, timeout=40)
    require(result.returncode == expected, f"unexpected exit for {args[0]} on {cwd.name}")
    require("private-" not in result.stdout + result.stderr, "private CLI output")
    if "junit" in args:
        if "--details" not in args:
            check_report(result.stdout, failed=bool(expected))
        document = ElementTree.fromstring(result.stdout)
        # Only the clock differs between invocations.
        for element in document.iter():
            element.attrib.pop("time", None)
        result.stdout = ElementTree.tostring(document)
    return result.stdout, result.stderr


def snapshot(source, binary, server, env):
    go(source, env, "build", "-buildvcs=false", "-o", str(binary), "./cmd/stepport")
    outputs = {}
    for package in (".", "./httpclient", "./httpmock", "./redis", "./postgresql"):
        outputs[package] = go(source, env, "doc", "-all", package)
    for owner, expected in (("", 99), ("redis", 107), ("postgresql", 103), ("redis,postgresql", 111)):
        flags = ("--catalogue", owner) if owner else ()
        for command in (("steps",), ("snippets",), ("snippets", "--guided")):
            args = command + flags
            outputs[args] = run_cli(binary, args, source, env)
            if command[0] == "snippets":
                require(len(json.loads(outputs[args][0])) == expected + 2 * ("--guided" in args),
                        "unexpected editor catalogue size")
    for owner, count in (("redis", 6), ("postgresql", 4)):
        args = ("check", "--catalogue", owner, "--strict", "features")
        outputs[args] = run_cli(binary, args, source / "acceptance" / owner, env)
        require(outputs[args][0].startswith(f"Checked {count} scenarios,"), "incorrect storage coverage")
    example = source / "examples/http"
    outputs["check"] = run_cli(binary, ("check", "--strict"), example, env)
    require(not server.requests, "offline command made an HTTP request")
    for server.status in (200, 503):
        for fmt in ("text", "junit"):
            for details in ((), ("--details",)):
                args = ("run", "--format", fmt, *details)
                outputs[server.status, args] = run_cli(binary, args, example, env, int(server.status == 503))
                require(server.requests == [("GET", "/health")], "expected one HTTP read")
                server.requests.clear()
    return outputs


def main():
    with tempfile.TemporaryDirectory(prefix="stepport-compat-") as tmp:
        release = Path(tmp) / "v0.7.0"
        extract_release(release)
        compare_sources(release)
        env = {k: v for k, v in os.environ.items() if not k.startswith(
            ("STEPPORT_", "RABBITMQ_", "AMQP_", "PLAYGROUND_", "REDIS_", "POSTGRES_"))}
        with HTTPServer(("127.0.0.1", 0), HealthHandler) as server:
            url = f"http://127.0.0.1:{server.server_port}"
            env.update(GOWORK="off", EXAMPLE_URL=url, APP_URL=url, CUSTOMER_URL=url + "/customer", BANK_URL=url + "/bank",
                       PLAYGROUND_TOKEN="private-example")
            server.requests = []
            thread = threading.Thread(target=server.serve_forever)
            thread.start()
            try:
                old = snapshot(release, Path(tmp) / "released", server, env)
                new = snapshot(ROOT, Path(tmp) / "candidate", server, env)
            finally:
                server.shutdown()
                thread.join()
        require(old.keys() == new.keys(), "changed comparison inventory")
        for key in old:
            require(old[key] == new[key], f"v0.7.0 output differs for {key}")
        print(f"Verified v0.7.0 ({BASELINE}), original features, grammar and {len(old)} API/CLI comparisons.")


if __name__ == "__main__":
    main()
