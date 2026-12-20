"""Repeat the DX 05 comparison from immutable inputs on disposable stacks."""

import argparse
from collections import Counter
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, HTTPServer
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import tempfile
from threading import Thread
from urllib.parse import urlsplit
import uuid

import run_payment as payment


SERVICE = "c1f05cdbd8203320068a0fecff029c21d0030c02"
RELEASE = "a35756e48c8e501871bedfdd561464ed7b9501c3"
CANDIDATE = "7223bd615c27fd95bfb739a2255b8efc09bfb54a"


def extract(root, revision):
    archive = subprocess.check_output(
        ["git", "archive", "--format=tar", revision], cwd=payment.ROOT,
        env=dict(os.environ, GIT_NO_REPLACE_OBJECTS="1", GIT_NO_LAZY_FETCH="1"),
    )
    with tarfile.open(fileobj=io.BytesIO(archive)) as files:
        if files.pax_headers.get("comment") != revision:
            raise RuntimeError("unexpected StepPort source revision")
        files.extractall(root, filter="data")


class PaymentObserver(BaseHTTPRequestHandler):
    """Count each physical POST and its status. Never record bodies or credentials."""

    timeout = 5

    def log_message(self, *args):
        pass

    def do_POST(self):
        self.server.observed.append(None)
        size = int(self.headers.get("Content-Length", "0"))
        if (self.path != "/payments" or not 0 < size <= 65536
                or self.headers.get_all("Authorization") != [self.server.expected_header]):
            self.send_error(400)
            return
        headers = {key: self.headers[key] for key in ("Content-Type", "Authorization", "X-Correlation-ID")}
        app = HTTPConnection("127.0.0.1", self.server.app_port, timeout=5)
        try:
            app.request("POST", "/payments", self.rfile.read(size), headers)
            reply = app.getresponse()
            self.server.observed[-1] = reply.status
            data = reply.read(65537)
            self.send_response(reply.status)
            self.send_header("Content-Type", reply.getheader("Content-Type", "application/json"))
            self.end_headers()
            self.wfile.write(data)
        finally:
            app.close()


def broken_feature(features):
    # Keep the original P27 receiver unchanged. Inject its override into P01.
    original = (features / "authorization.feature").read_text(encoding="utf-8")
    diagnostic = (features / "diagnostics.feature").read_text(encoding="utf-8").partition("  @P27\n")[2]
    send = '    When I send an HTTP request to "create-payment" using "requests/payment.json"'
    start = "    And I set the HTTP request headers\n"
    if diagnostic.count(start) != 1 or send not in diagnostic or send not in original:
        raise RuntimeError("expected P27 header table and P01 payment send")
    override = start + diagnostic.partition(start)[2].partition(send)[0]
    if override.count("${env.INVALID_TOKEN}") != 1:
        raise RuntimeError("unexpected P27 override")
    return original.replace(send, override + send, 1)


def repair_trial(root, cli, env, details):
    app = urlsplit(env["APP_URL"])
    if app.scheme != "http" or app.hostname != "127.0.0.1" or not app.port:
        raise RuntimeError("expected a disposable Playground on loopback")
    cwd = root / "acceptance"
    broken = cwd / "broken.feature"
    broken.write_text(broken_feature(cwd / "features"), encoding="utf-8")
    invalid = uuid.uuid4().hex
    with HTTPServer(("127.0.0.1", 0), PaymentObserver) as observer:
        observer.app_port = app.port
        observer.observed = []
        env = dict(env, INVALID_TOKEN=invalid, APP_URL=f"http://127.0.0.1:{observer.server_port}")
        thread = Thread(target=observer.serve_forever, daemon=True)
        thread.start()
        try:
            for file, expected in (("broken.feature", 401), ("features/authorization.feature", 201)):
                token = invalid if expected == 401 else env["PLAYGROUND_TOKEN"]
                observer.expected_header = "Bearer " + token
                flags = ["--details"] if details else []
                result = subprocess.run([cli, "run", *flags, "--tags", "@P01", file], cwd=cwd, env=env,
                                        capture_output=True, text=True, timeout=45)
                if any(value in result.stdout + result.stderr for value in (invalid, env["PLAYGROUND_TOKEN"])):
                    raise RuntimeError("credential in CLI output")
                if observer.observed != [expected] or result.returncode != int(expected == 401):
                    raise RuntimeError("unexpected HTTP history or exit code during repair")
                observer.observed.clear()
                if expected == 201:
                    if result.stdout.strip() != "Passed 1 scenario, 8 steps." or result.stderr:
                        raise RuntimeError("repair did not restore P01")
                elif details:
                    report = json.loads(result.stderr)
                    if (report.get("step"), report.get("category"), report.get("expected"),
                            report.get("actual")) != ("httpclient.status", "mismatch", 201, 401):
                        raise RuntimeError("incorrect detailed status failure")
                elif "httpclient.status failed" not in result.stderr:
                    raise RuntimeError("missing original status failure")
        finally:
            observer.shutdown()
            thread.join()
    print("Authorization repair verified: 401 then 201, one POST per run, no token in output.", flush=True)


def check_controls(root, env):
    result = subprocess.run(
        ["go", "test", "-race", "-count=1", "-json", "-run", "^TestAuthorControl", "./httpmock"],
        cwd=root, env=env, text=True, stdout=subprocess.PIPE,
    )
    names = payment.passed_tests(result)
    for name, cases in (("TestAuthorControls", 11), ("TestAuthorControlDuplicate", 3)):
        children = [test for test in names if test.startswith(name + "/")]
        if names.count(name) != 1 or len(children) != cases or len(set(children)) != cases:
            raise RuntimeError(f"expected {cases} distinct passing cases for {name}")


def check_inventory(executions):
    expected = Counter(f"@P{i:02d}" for i in range(1, 78) if i not in (30, 31))
    expected["@P01"] += 1
    observed = Counter()
    for name, count in executions.items():
        observed[name.partition("/")[2]] += count
    if observed != expected:
        raise RuntimeError("expected 75 HTTP scenarios and only the P01 replay")


def compare(source):
    # Neither archive is checked out over the user's files. Apply exactly the same
    # test harness to both. No implementation or reference feature is patched.
    with tempfile.TemporaryDirectory(prefix="stepport-review-") as temp:
        playground = Path(temp, "playground")
        playground.mkdir()
        payment.checkout(playground, source, revision=SERVICE)
        print(f"Playground {SERVICE}", flush=True)
        snippets = {}
        for revision in (RELEASE, CANDIDATE):
            root = Path(temp, revision)
            print(f"StepPort Go {revision}", flush=True)
            extract(root, revision)
            payment.check_contract_fixtures(playground, root)
            controls = Path("httpmock/author_control_test.go")
            shutil.copyfile(payment.ROOT / controls, root / controls)
            env = dict(os.environ, GOWORK="off")
            check_controls(root, env)
            cli = root / ("stepport.exe" if os.name == "nt" else "stepport")
            subprocess.run(["go", "build", "-o", cli, "./cmd/stepport"], cwd=root, env=env, check=True)
            exported = json.loads(subprocess.check_output([cli, "snippets"], cwd=root, env=env, timeout=30))
            snippets[revision] = {key: (item["prefix"], item["body"]) for key, item in exported.items()}
            payment.run(playground, exercise=lambda service: repair_trial(root, cli, service, revision == CANDIDATE))
            check_inventory(payment.run(playground, root=root))
        if len(snippets[RELEASE]) != 93 or len(snippets[CANDIDATE]) != 99 or any(
                snippets[CANDIDATE].get(key) != value for key, value in snippets[RELEASE].items()):
            raise RuntimeError("unexpected snippet count, prefix or body")
        print("Verified 93 retained snippet prefixes and bodies.", flush=True)
        candidate = Path(temp, CANDIDATE)
        payment.run(playground, root=candidate, pilots=True)
        # Also exercise the untouched release features with the new library.
        # Replace the entire directory rather than overlaying individual files.
        print("Candidate running v0.5.0 features unchanged", flush=True)
        features = Path("acceptance/features")
        (candidate / features).rename(candidate / "candidate-features")
        shutil.copytree(Path(temp, RELEASE) / features, candidate / features)
        check_inventory(payment.run(playground, root=candidate))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("clone", type=Path, nargs="?", help="local Playground Git clone")
    args = parser.parse_args()
    compare(args.clone.resolve(strict=True) if args.clone else payment.PLAYGROUND)
