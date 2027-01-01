"""Compare the checkout with the local v0.8.0 Git tag using only loopback services."""

from http.server import HTTPServer
import io
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
import threading

from check_consumer import HealthHandler, ROOT, go, passed_tests, require, snippet_export
from compare_messaging import run_cli, snapshot

BASELINE = "ac6d7b00827a34b67d1fcc9b6ce4cee2dc206518"


def extract_release(directory):
    # Check the archive identity before extracting or building any release code.
    result = subprocess.run(["git", "archive", "--format=tar", "refs/tags/v0.8.0^{commit}"],
                            cwd=ROOT, env=dict(os.environ, GIT_NO_LAZY_FETCH="1", GIT_NO_REPLACE_OBJECTS="1"),
                            capture_output=True, timeout=60)
    require(result.returncode == 0, "use a clone with the v0.8.0 tag")
    with tarfile.open(fileobj=io.BytesIO(result.stdout)) as archive:
        require(archive.pax_headers.get("comment") == BASELINE, "unexpected v0.8.0 commit")
        archive.extractall(directory, filter="data")


def compare_sources(release, candidate):
    # Strict checks select by tags. A new expected failure could evade them.
    def features(root):
        return {p.relative_to(root) for p in root.rglob("*.feature")}

    for folder in ("features", "postgresql/features", "redis/features", "rabbitmq/features"):
        path = Path("acceptance") / folder
        require(features(release / path) == features(candidate / path), f"review v0.8.0 features in {folder}")
    owners = Path("spec/optional-catalogues.json")
    legacy = json.loads((release / owners).read_bytes())
    require(json.loads((candidate / owners).read_bytes()) == [*legacy, "s3"], "unexpected catalogue changes")
    # Compare every original contract, example, feature, configuration and
    # fixture. Accept changes to the test drivers and their documentation.
    for folder in ("spec", "acceptance", "examples"):
        for old in (release / folder).rglob("*"):
            path = old.relative_to(release)
            if not old.is_file() or path == owners or (folder == "acceptance" and old.suffix in (".md", ".go")):
                continue
            new = candidate / path
            require(new.is_file() and old.read_bytes() == new.read_bytes(), f"review v0.8.0 changes to {path}")


def usage(binary, source, env):
    help_text, errors = run_cli(binary, ("--help",), source, env)
    require(help_text and not errors, "expected help on stdout")
    for args in (("check", "--catalogue", "private-unknown"), ("run", "--catalogue", "s3")):
        require(run_cli(binary, args, source, env, 2) == ("", help_text), "expected usage on stderr")
    return help_text


def capture(source, binary, server, env):
    # Reuse the original 28 checks for HTTP, storage, the CLI and JUnit.
    outputs = snapshot(source, binary, server, env)
    outputs["./rabbitmq"] = go(source, env, "doc", "-all", "./rabbitmq")
    build = json.loads(go(source, env, "version", "-m", "-json", binary))
    outputs["CLI dependencies"] = build["Deps"]
    for owners, total in (("rabbitmq", 104), ("rabbitmq,postgresql", 108),
                          ("rabbitmq,redis", 112), ("rabbitmq,postgresql,redis", 116)):
        for command in (("steps",), ("snippets",), ("snippets", "--guided")):
            args = (*command, "--catalogue", owners)
            outputs[args] = run_cli(binary, args, source, env)
            if command[0] == "snippets":
                require(len(snippet_export(outputs[args][0])) == total + 2 * ("--guided" in args),
                        "unexpected RabbitMQ editor catalogue size")

    directory = source / "acceptance"
    # P25 lacks a fixture by design. P26 and P27 fail only at execution.
    for options, count in (
        (("--tags", "~@needs-notifications && ~@expected-failure"), 68),
        (("--config", "notifications.yaml", "--tags", "@needs-notifications"), 4),
        (("--tags", "@P26,@P27"), 2),
        (("--tags", "@P25"), 0),
        (("--catalogue", "rabbitmq"), 13),
    ):
        args = ("check", "--strict", *options, "features")
        cwd = directory / "rabbitmq" if options[0] == "--catalogue" else directory
        outputs[args] = run_cli(binary, args, cwd, env, int(count == 0))
        if count:
            require(outputs[args][0].startswith(f"Checked {count} scenarios,"), "incorrect scenario count")
    outputs["usage"] = usage(binary, source, env)
    outputs["./spec"] = go(source, env, "doc", "./spec")
    require(not server.requests, "offline command contacted a service")

    server.status = 200
    for package in ("./examples/core", "./examples/http"):
        outputs[package] = passed_tests(source, env, package)
        require({"TestStandalone", "TestExistingGodog"} <= outputs[package], "missing passing Go examples")
    require(server.requests == [("GET", "/health")] * 2, "expected two Go example reads")
    server.requests.clear()
    override = dict(env, EXAMPLE_URL="http://127.0.0.1:1", STEPPORT_HTTPCLIENT__BASEURL=env["EXAMPLE_URL"])
    outputs["override"] = run_cli(binary, ("run", "--config", "stepport.yaml"), source / "examples/http", override)
    require(server.requests == [("GET", "/health")], "expected one override read")
    server.requests.clear()
    return outputs


def compare(old, new):
    require(old.keys() == new.keys(), "changed comparison inventory")
    for key, expected in old.items():
        if key == "usage":
            expected = expected.replace("postgresql, rabbitmq or redis offline",
                                        "postgresql, rabbitmq, redis or s3 offline", 1)
        if key == "./spec":
            expected = expected.replace("func StepFamilies()", "func S3Catalogue() string\nfunc StepFamilies()", 1)
        require(expected == new[key], f"v0.8.0 output differs for {key}")


def main():
    with tempfile.TemporaryDirectory(prefix="stepport-s3-compat-") as tmp:
        release = Path(tmp) / "v0.8.0"
        extract_release(release)
        compare_sources(release, ROOT)
        env = {k: v for k, v in os.environ.items() if not k.startswith(
            ("STEPPORT_", "RABBITMQ_", "AMQP_", "PLAYGROUND_", "REDIS_", "POSTGRES_", "AWS_", "S3_"))}
        with HTTPServer(("127.0.0.1", 0), HealthHandler) as server:
            url = f"http://127.0.0.1:{server.server_port}"
            env.update(GOWORK="off", EXAMPLE_URL=url, APP_URL=url, CUSTOMER_URL=url + "/customer", BANK_URL=url + "/bank",
                       NOTIFICATION_URL=url + "/notifications", PLAYGROUND_TOKEN="private-example", INVALID_TOKEN="private-token",
                       AWS_CONFIG_FILE=os.devnull, AWS_SHARED_CREDENTIALS_FILE=os.devnull,
                       AWS_ENDPOINT_URL=url, AWS_ENDPOINT_URL_S3=url,
                       AWS_CONTAINER_CREDENTIALS_FULL_URI=url + "/private-credentials", AWS_EC2_METADATA_SERVICE_ENDPOINT=url)
            server.requests = []
            thread = threading.Thread(target=server.serve_forever)
            thread.start()
            try:
                old = capture(release, Path(tmp) / "released", server, env)
                new = capture(ROOT, Path(tmp) / "candidate", server, env)
            finally:
                server.shutdown()
                thread.join()
        compare(old, new)
        print(f"Verified v0.8.0 ({BASELINE}), earlier contracts, examples and {len(old)} comparisons.")


if __name__ == "__main__":
    main()
