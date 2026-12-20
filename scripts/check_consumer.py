"""Test the CLI, HTTP and optional Go extensions in a fresh module without Docker."""

import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer
from xml.etree import ElementTree

ROOT = Path(__file__).resolve().parents[1]
MODULE = "github.com/stepport/stepport-go"
FAILURE = "features/health.feature:5: httpclient.status failed"


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def go(directory, env, *args):
    return subprocess.check_output(
        ["go", *args], cwd=directory, env=env, text=True, timeout=300
    )


def passed_tests(directory, env, *args):
    events = go(directory, env, "test", "-race", "-count=1", "-json", *args)
    return {event["Test"] for event in map(json.loads, events.splitlines())
            if event["Action"] == "pass" and "Test" in event}


def install(directory, env, revision):
    binary = Path(env["GOBIN"]) / "stepport"
    go(directory, env, "mod", "init", "example.test/health")
    if revision:
        go(directory, env, "install", f"{MODULE}/cmd/stepport@{revision}")
        go(directory, env, "get", f"{MODULE}@{revision}")
    else:
        go(ROOT, env, "install", "./cmd/stepport")
        go(directory, env, "mod", "edit", f"-require={MODULE}@v0.0.0", f"-replace={MODULE}={ROOT}")

    # Take the example and catalogue from the module the consumer actually gets.
    module = json.loads(go(directory, env, "list", "-m", "-json", MODULE))
    source = Path(module["Dir"])
    example = directory / "http"
    shutil.copytree(source / "examples/http", example)
    go(directory, env, "mod", "tidy")
    go(directory, env, "mod", "verify")
    # Installing the CLI or running the HTTP example must not link either optional reader.
    deps = go(directory, env, "list", "-deps", "-test", "./http", f"{MODULE}/cmd/stepport").splitlines()
    optional = ("github.com/jackc/pgx/", "github.com/gomodule/redigo/", MODULE + "/postgresql", MODULE + "/redis")
    require(not any(pkg.startswith(optional) for pkg in deps), "HTTP consumer or CLI linked a storage reader")
    if revision:
        selected = json.loads(go(directory, env, "list", "-m", "-json", MODULE))
        build = json.loads(go(directory, env, "version", "-m", "-json", binary))
        require("Replace" not in selected and selected["Dir"] == module["Dir"],
                "the consumer must use the requested module without replacement")
        require(all(build["Main"][key] == selected[key] for key in ("Path", "Version", "Sum")),
                "CLI and library module versions or checksums differ")
        print(f"Installed {revision} as {selected['Version']} for both CLI and library.")
    return binary, example, source


class HealthHandler(BaseHTTPRequestHandler):
    timeout = 5

    def log_message(self, *args):
        pass

    def log_request(self, *args):
        self.server.requests.append((self.command, self.path))

    def do_GET(self):
        self.send_response(self.server.status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Set-Cookie", "session=private-cookie")
        self.end_headers()
        self.wfile.write(b'{"status":"UP"}' if self.server.status == 200 else b'{"error":"private-body"}')


def check_report(output, failed):
    suite = ElementTree.fromstring(output)
    require(suite.tag == "testsuite" and suite.get("name") == "StepPort" and len(suite) == 1,
            "expected one StepPort JUnit case")
    counts = [suite.get(key) for key in ("tests", "failures", "errors", "skipped")]
    require(counts == ["1", str(int(failed)), "0", "0"], "incorrect JUnit counts")
    case = suite[0]
    require(case.tag == "testcase" and case.get("name") == "features/health.feature:3",
            "incorrect JUnit scenario location")
    if failed:
        require(len(case) == 1 and case[0].tag == "failure" and case[0].get("message") == FAILURE
                and case[0].text == FAILURE, "incorrect JUnit failure")
    else:
        require(len(case) == 0, "expected a passing JUnit case")


def exercise(server, binary, example, source, env, *, author_tools):
    url = f"http://127.0.0.1:{server.server_port}"
    env["EXAMPLE_URL"] = url
    server.status = 200
    server.requests = []

    def check_requests(label, count):
        require(server.requests == [("GET", "/health")] * count,
                f"{label}: expected {count} GET /health requests")
        server.requests.clear()

    passed = passed_tests(example, env, "./...")
    require({"TestStandalone", "TestExistingGodog"} <= passed, "missing passing Go examples")
    check_requests("Go examples", 2)
    print("TestStandalone and TestExistingGodog passed.")

    def cli(*args, code=0, requests=0, diagnostic="", cwd=example):
        result = subprocess.run([binary, *args], cwd=cwd, env=env,
                                capture_output=True, text=True, timeout=30)
        label = "stepport " + " ".join(args)
        check_requests(label, requests)
        require(result.returncode == code, f"{label}: expected exit {code}, got {result.returncode}")
        private = (url, "private-")
        if args[0] in ("check", "run"):
            private += ("The service is up", "the HTTP response status should be 200")
        require(not any(s in result.stdout + result.stderr for s in private),
                f"{label}: unsafe output")
        if code == 2:
            require(result.stderr.startswith("Usage: stepport "), "expected usage on stderr")
        elif diagnostic is None:
            fields = json.loads(result.stderr)
            require(fields["category"] == "mismatch" and fields["step"] == "httpclient.status"
                    and fields["line"] == 5 and fields["expected"] == 200 and fields["actual"] == 503,
                    "incorrect status evidence")
            if "junit" in args:
                problem = ElementTree.fromstring(result.stdout)[0][0]
                require(problem.get("message") == problem.text == result.stderr.strip(),
                        "JUnit and stderr details differ")
        else:
            require(result.stderr == diagnostic, f"{label}: unexpected diagnostic")
        return result.stdout

    require(cli("check") == "Checked 1 scenario, 3 steps.\n", "incorrect check summary")
    snippets = json.loads(cli("snippets"))
    catalogue = json.loads((source / "spec/steps.json").read_text())
    require(snippets.keys() == {step["id"] for step in catalogue}
            and snippets["httpclient.status"]["prefix"] == "sp-httpclient-status",
            "snippets do not match the step catalogue")
    if author_tools:
        empty = example.parent / "offline"
        empty.mkdir()
        require("--strict" in cli("--help", cwd=empty), "missing check option")
        for query, step in (("retry", "httpmock.attemptStatus"),
                            ("response time", "httpclient.timeMaximum"),
                            ("duplicate notifications", "httpmock.windowExact")):
            require(step in cli("steps", *query.split(), cwd=empty), "missing search result")
        require("httpmock.windowExact" in cli("steps", "--family", "window", cwd=empty)
                and "the HTTP response status should be 201" in
                cli("steps", "--id", "httpclient.status", cwd=empty), "missing offline example")
        guided = json.loads(cli("snippets", "--guided", cwd=empty))
        require(guided.keys() == snippets.keys() | {"starter.health", "starter.payment"}
                and "sp-httpclient-status" in guided["httpclient.status"]["prefix"],
                "guided completions lost a step or prefix")
        feature = empty / "starter.feature"
        feature.write_text("\n".join(guided["starter.health"]["body"]) + "\n", encoding="utf-8")
        require(cli("check", "--strict", str(feature)) == "Checked 1 scenario, 3 steps.\n",
                "guided health feature did not validate")
        require(cli("run", str(feature), requests=1) == "Passed 1 scenario, 3 steps.\n",
                "guided health feature did not pass")
        # A released CLI may predate direct checks of a named response.
        if "httpclient.namedStatus" in snippets:
            for step in ("httpclient.namedStatus", "httpmock.countExact", "httpclient.downloadSaveHeader",
                         "httpclient.nextEvent", "httpclient.eventType", "httpclient.eventID"):
                require(step in guided and step in cli("steps", "--id", step, cwd=empty),
                        "missing result operation")
            feature.write_text('Feature: Check by name\n  Scenario: Health\n'
                               '    Given I name the next HTTP request "probe"\n'
                               '    When I send an HTTP request to "health"\n'
                               '    Then the HTTP response status for "probe" should be 200\n'
                               '    And the HTTP response status should be 200\n', encoding="utf-8")
            require(cli("run", str(feature), requests=1) == "Passed 1 scenario, 4 steps.\n",
                    "named status failed or repeated the request")
    require(not cli("run", "--tags", "@private-empty", code=1,
                    diagnostic="stepport run: no scenarios selected\n"), "unexpected selection output")
    require(not cli("run", "--tags", "@private-invalid,", code=2), "unexpected usage output")

    require(cli("run", requests=1) == "Passed 1 scenario, 3 steps.\n", "incorrect run summary")
    # The scalar override takes precedence even when the YAML reference is missing.
    env["STEPPORT_HTTPCLIENT__BASEURL"] = env.pop("EXAMPLE_URL")
    check_report(cli("run", "--format", "junit", requests=1), failed=False)
    server.status = 503
    error = f"stepport run: {FAILURE}\n"
    require(not cli("run", code=1, requests=1, diagnostic=error), "unexpected failure output")
    check_report(cli("run", "--format", "junit", code=1, requests=1, diagnostic=error), failed=True)
    if author_tools:
        for fmt in ("text", "junit"):
            cli("run", "--details", "--format", fmt, code=1, requests=1, diagnostic=None)
    print("CLI checks passed, including request counts, diagnostics, snippets JSON and JUnit XML.")


def check_extensions(directory, env):
    # Test the catalogues and features from the same version as the HTTP consumer.
    version = go(directory, env, "list", "-m", "-f", "{{.Version}}", MODULE).strip()
    for name, scenario in (("PostgreSQL", "P30"), ("Redis", "P31")):
        package = name.lower()
        test = f"Test{name}Catalogue"
        go(directory, env, "get", f"{MODULE}/{package}@{version}")
        go(directory, env, "mod", "verify")
        passed = passed_tests(directory, env, "-run", f"^{test}$", f"{MODULE}/acceptance/{package}")
        require(test in passed, f"missing passing {name} registration test")
        print(f"{name} registration and {scenario} step matching passed without a database.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--revision", help="install a remote full commit SHA instead of the checkout")
    revision = parser.parse_args().revision
    if revision is not None and not re.fullmatch("[0-9a-f]{40}", revision):
        parser.error("--revision requires a full 40-character commit SHA")

    with tempfile.TemporaryDirectory() as tmp:
        directory = Path(tmp)
        env = {k: v for k, v in os.environ.items() if not k.startswith("STEPPORT_") and k != "EXAMPLE_URL"}
        env.update(GOWORK="off", GOBIN=str(directory / "bin"))
        binary, example, source = install(directory, env, revision)
        with HTTPServer(("127.0.0.1", 0), HealthHandler) as server:
            thread = threading.Thread(target=server.serve_forever)
            thread.start()
            try:
                # --revision also verifies released versions predating the author tools.
                exercise(server, binary, example, source, env,
                         author_tools=revision is None or (source / "spec/families.go").is_file())
            finally:
                server.shutdown()
                thread.join()
        check_extensions(directory, env)


if __name__ == "__main__":
    main()
