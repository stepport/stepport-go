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
    passed = set()
    for event in map(json.loads, events.splitlines()):
        require(event["Action"] != "skip", "unexpected consumer test skip")
        if event["Action"] == "pass" and "Test" in event:
            passed.add(event["Test"])
    return passed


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
    # The library, HTTP example and CLI must stay independent of the S3 SDK.
    aws = ("github.com/aws/aws-sdk-go-v2", "github.com/aws/smithy-go", MODULE + "/internal/s3reader", MODULE + "/s3")
    core = go(directory, env, "list", "-buildvcs=false", "-deps", MODULE).splitlines()
    require(not any(pkg.startswith(aws) for pkg in core), "core linked the S3 reader")
    deps = go(directory, env, "list", "-buildvcs=false", "-deps", "-test", "./http", f"{MODULE}/cmd/stepport").splitlines()
    optional = ("github.com/jackc/pgx/", "github.com/gomodule/redigo/", MODULE + "/postgresql", MODULE + "/redis",
                "github.com/rabbitmq/amqp091-go", MODULE + "/rabbitmq", *aws)
    require(not any(pkg.startswith(optional) for pkg in deps), "HTTP consumer or CLI linked an optional extension")
    build = json.loads(go(directory, env, "version", "-m", "-json", binary))
    require(not any(dep["Path"] in ("github.com/gomodule/redigo", "github.com/jackc/pgx/v5",
                                    "github.com/rabbitmq/amqp091-go") or dep["Path"].startswith(aws)
                    for dep in build["Deps"]), "installed CLI linked an optional driver")
    if revision:
        selected = json.loads(go(directory, env, "list", "-m", "-json", MODULE))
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


def check_storage_catalogues(cli, empty, source, defaults, guided):
    """Discover each catalogue with no project files or reader imports."""
    require("--catalogue" in cli("--help", cwd=empty), "missing catalogue option")
    optional = set()
    for provider, step_id, registration in (("redis", "redis.waitMatch", "NewRecords"),
                                            ("postgresql", "postgresql.wait", "NewResults")):
        data = json.loads((source / "spec" / f"{provider}.json").read_text(encoding="utf-8"))
        forms = {form["id"]: form for form in [data["step"], *data["additionalSteps"]]}
        selected = cli("steps", "--catalogue", provider, "--id", step_id, cwd=empty)
        require(all(text in selected for text in (step_id, forms[step_id]["example"],
                                                  forms[step_id]["pattern"], registration)),
                f"missing {provider} discovery or registration instructions")
        snippets = snippet_export(cli("snippets", "--catalogue", provider, cwd=empty))
        require(snippets.keys() == defaults.keys() | forms.keys(), f"unexpected {provider} snippets")
        optional.update(forms)

    both = cli("snippets", "--catalogue", "redis,postgresql", "--guided", cwd=empty)
    require(both == cli("snippets", "--guided", "--catalogue", "postgresql", "--catalogue", "redis", cwd=empty),
            "catalogue order changed guided output")
    combined = snippet_export(both)
    require(len(optional) == 12 and combined.keys() == guided.keys() | optional
            and all(combined[k] == v for k, v in guided.items()),
            "selecting storage changed built-in snippets or starters")
    for step in optional:
        prefixes = combined[step]["prefix"]
        require(isinstance(prefixes, list) and len(set(prefixes)) == 2
                and "sp-" + step.replace(".", "-") in prefixes, "missing storage completion prefix")


def check_storage_feature(cli, example, directory):
    """Use consumer-owned bindings before installing either reader."""
    # The HTTP example can inherit read-only modes from the Go module cache.
    # Write all project data in the consumer's own directory.
    shutil.copyfile(example / "stepport.yaml", directory / "stepport.yaml")
    fixtures = directory / "fixtures"
    fixtures.mkdir()
    feature = directory / "inventory.feature"
    feature.write_text("""Feature: Inventory
  Scenario: Check the cache and inventory history
    Given I generate a UUID as "sku"
    When I send an HTTP request to "health"
    Then the HTTP response status should be 200
    And the Redis record "stock" for "sku" should match "stock.json" within "3s"
    And I save the Redis record "stock" for "sku" field "$.sku" as "cachedSku"
    And the PostgreSQL query "stockBySku" should return rows using "inventory.json" within "3s"
    And I save the PostgreSQL result "stockBySku" field "$[0].sku" as "storedSku"
""", encoding="utf-8")
    stock = fixtures / "stock.json"
    inventory = fixtures / "inventory.json"
    both = ("--catalogue", "redis,postgresql")

    def select(*args, **kwargs):
        return cli(*args, feature.name, cwd=directory, **kwargs)

    # Even the first HTTP step must not run if a later step is unsupported.
    select("run", code=1, diagnostic=("inventory.feature:6", "undefined"))
    select("run", *both, code=2)
    select("check", "--catalogue", "private-unknown", code=2)
    select("check", *both, code=1, diagnostic=("inventory.feature:6", "redis.waitMatch"))
    stock.write_text('{"sku":"${sku}","quantity":7}', encoding="utf-8")
    select("check", "--catalogue", "redis", code=1, diagnostic=("inventory.feature:8", "undefined"))
    inventory.write_text('{"bindings":["${sku}"],"order":"ordered","expected":"private-invalid"}', encoding="utf-8")
    select("check", "--strict", *both, code=1, diagnostic=("inventory.feature:8", "postgresql.wait"))
    inventory.write_text('{"bindings":["${sku}"],"order":"ordered",'
                         '"expected":[{"sku":"${sku}","quantity":7}]}', encoding="utf-8")
    observed = ("redis.waitMatch", "redis.capture", "postgresql.wait", "postgresql.capture")
    deferred = tuple(f"inventory.feature:{line}: {step}: deferred:" for line, step in enumerate(observed, 6))
    for flags in ((), ("--strict",)):
        summary = select("check", *flags, *both, diagnostic=(*deferred, "registered Go suite"))
        require(summary == "Checked 1 scenario, 7 steps.\n", "incorrect mixed scenario summary")
    print("Offline Redis and PostgreSQL discovery, snippets and mixed checks passed before reader installation.")


def snippet_export(text):
    # A normal dict silently overwrites duplicate IDs and nested fields.
    def unique(pairs):
        fields = dict(pairs)
        require(len(fields) == len(pairs), "duplicate snippet ID or field")
        return fields

    try:
        entries = json.loads(text, object_pairs_hook=unique)
    except json.JSONDecodeError:
        raise SystemExit("invalid snippets JSON") from None
    require(isinstance(entries, dict), "expected a JSON object of snippets")
    aliases = set()
    for item in entries.values():
        require(isinstance(item, dict) and "prefix" in item, "missing snippet prefix")
        prefixes = item["prefix"] if isinstance(item["prefix"], list) else [item["prefix"]]
        require(prefixes, "missing snippet prefix")
        for prefix in prefixes:
            require(isinstance(prefix, str) and prefix and prefix not in aliases, "invalid or duplicate editor prefix")
            aliases.add(prefix)
    return entries


def check_catalogue(cli, empty, source, defaults, guided, provider, prior):
    """Check discovery and completion compatibility before installing the extension."""
    data = json.loads((source / f"spec/{provider}.json").read_text(encoding="utf-8"))
    forms = [data["step"], *data["additionalSteps"]]
    ids = {form["id"] for form in forms}
    flags = ("--catalogue", provider)
    require(provider in cli("--help", cwd=empty), f"missing {provider} help")
    for form in forms:
        text = cli("steps", *flags, "--id", form["id"], cwd=empty)
        require(all(form[k] in text for k in ("id", "pattern", "example")) and "registered Go suite" in text,
                f"incomplete {provider} step guide")
    mixed = ("--catalogue", f"{prior},{provider}")
    repeated = (*flags, "--catalogue", prior)
    for command in (("steps",), ("snippets",), ("snippets", "--guided")):
        require(cli(*command, *mixed, cwd=empty) == cli(*command, *repeated, cwd=empty),
                "catalogue order changed CLI output")
    plain = {}
    for options, ordinary in (((), defaults), (("--guided",), guided)):
        previous = snippet_export(cli("snippets", "--catalogue", prior, *options, cwd=empty))
        selected = snippet_export(cli("snippets", *flags, *options, cwd=empty))
        combined = snippet_export(cli("snippets", *mixed, *options, cwd=empty))
        require(combined.keys() == previous.keys() | ids and selected.keys() == ordinary.keys() | ids
                and all(selected[k] == ordinary[k] for k in ordinary)
                and all(previous[k] == combined[k] for k in previous)
                and all(selected[k] == combined[k] for k in selected), "snippet selection changed existing entries")
        for step in ids:
            item = selected[step]
            prefix = "sp-" + step.replace(".", "-")
            if not options:
                require(item["prefix"] == prefix, f"missing {provider} completion")
                plain[step] = item
                continue
            prefixes = item["prefix"]
            require(isinstance(prefixes, list) and len(prefixes) == 2 and prefixes[0] == prefix
                    and item == dict(plain[step], prefix=prefixes), f"changed {provider} guided snippet")
            if provider == "s3":
                require(prefixes[1] == "sp-objects-" + step.split(".")[1]
                        and item["scope"] == "cucumber,gherkin" and "registered Go suite" in item["description"]
                        and len(item["body"]) == 1 and "${1:report}" in item["body"][0],
                        "incomplete S3 guided snippet")
    cli("steps", *flags, *flags, cwd=empty, code=2)
    cli("snippets", "--catalogue", f"{provider},unknown", cwd=empty, code=2)
    return ids


def check_messaging(cli, empty, source, defaults, guided, env):
    """Check offline authoring before the consumer installs any optional package."""
    ids = check_catalogue(cli, empty, source, defaults, guided, "rabbitmq", "redis,postgresql")
    require(len(ids) == 5 and len(defaults) == 99, "unexpected messaging or built-in form count")
    flags = ("--catalogue", "rabbitmq")
    require("rabbitmq.send" in cli("steps", *flags, "command", cwd=empty), "command search failed")
    mixed = ("--catalogue", "redis,rabbitmq,postgresql")
    repeated = (*flags, "--catalogue=postgresql", "--catalogue", "redis")

    # Static checks get only inert HTTP settings. The request-counting server
    # catches accidental execution. No AMQP installation or URL is supplied.
    directory = source / "acceptance/rabbitmq"
    env.update(APP_URL=env["EXAMPLE_URL"], BANK_URL=env["EXAMPLE_URL"] + "/bank",
               CUSTOMER_URL=env["EXAMPLE_URL"] + "/customer",
               PLAYGROUND_TOKEN="private-payment")
    try:
        for options in ((), ("--strict",)):
            summary = cli("check", *options, *flags, "features", cwd=directory,
                          diagnostic=tuple(f"{step}: deferred:" for step in sorted(ids)))
            require(summary == "Checked 13 scenarios, 382 steps.\n", "incomplete RabbitMQ corpus")
    finally:
        for key in ("APP_URL", "BANK_URL", "CUSTOMER_URL", "PLAYGROUND_TOKEN"):
            env.pop(key)
    feature = empty / "commands.feature"
    sample = """Feature: Check a mixed consumer
  Scenario: Cross-provider authoring
    Given I generate a UUID as "sku"
    And I start the RabbitMQ observer "stock"
    When I send an HTTP request to "health"
    Then the RabbitMQ observer "stock" should receive an event matching "stock.json" within "1s"
    And the RabbitMQ observer "stock" delivery count over "1s" should equal 1
    And I save the RabbitMQ observer "stock" field "$.body.sku" as "observed"
    And the Redis record "stock" for "observed" should match "stock.json" within "3s"
    And the PostgreSQL query "stockBySku" should return rows using "inventory.json" within "3s"
"""
    feature.write_text(sample, encoding="utf-8")
    warning = ("registered Go suite", "rabbitmq.match: deferred:", "redis.waitMatch: deferred:", "postgresql.wait: deferred:")
    for selected in (mixed, repeated):
        require(cli("check", "--strict", *selected, feature.name, cwd=empty, diagnostic=warning)
                == "Checked 1 scenario, 8 steps.\n", "incorrect mixed feature count")
    cli("run", *flags, feature.name, cwd=empty, code=2)
    cli("run", "--format", "junit", feature.name, cwd=empty, code=1, diagnostic=("undefined",))
    for text, reason in (
        (sample.replace("RabbitMQ observer", "RabbitMQ obsever"), "undefined"),
        (sample.replace('"stock.json" within "1s"', '"private-missing.json" within "1s"'), "rabbitmq.match"),
    ):
        feature.write_text(text, encoding="utf-8")
        cli("check", "--strict", *mixed, feature.name, cwd=empty, code=1, diagnostic=(reason,))
    print("All five RabbitMQ forms, 13 scenarios, mixed checks and unique completions passed offline.")


def check_s3_feature(cli, directory):
    """Use the consumer's HTTP project and local descriptor without installing any driver."""
    feature = directory / "objects.feature"
    fixtures = directory / "fixtures"
    descriptor = fixtures / "report.json"
    report = {"contentType": "application/json", "metadata": {"report-id": "${sku}"},
              "lengthFrom": "report.txt", "sha256From": "report.txt", "json": "body.json"}
    for filename in ("report.txt", "body.json"):
        (fixtures / filename).write_text('{"id":"${sku}"}', encoding="utf-8")
    descriptor.write_text(json.dumps(report), encoding="utf-8")
    sample = """Feature: private-export
  Scenario: Check publication and reuse its verified ID
    Given I generate a UUID as "sku"
    When I send an HTTP request to "health"
    Then the S3 object "report" should match "report.json" within "3s"
    And I save the S3 object "report" field "$.body.id" as "objectReportId"
    When I send an HTTP request to "GET /reports/${objectReportId}"
    Then the Redis record "stock" for "objectReportId" should match "stock.json" within "3s"
"""
    feature.write_text(sample, encoding="utf-8")
    mixed = ("--catalogue", "s3,redis,postgresql,rabbitmq")
    repeated = ("--catalogue=rabbitmq,postgresql", "--catalogue", "redis", "--catalogue", "s3")
    deferred = ("objects.feature:5: s3.waitMatch: deferred:", "objects.feature:6: s3.capture: deferred:",
                "objects.feature:8: redis.waitMatch: deferred:", "registered Go suite")
    for flags in (mixed, repeated):
        require(cli("check", "--strict", *flags, feature.name, cwd=directory, diagnostic=deferred)
                == "Checked 1 scenario, 6 steps.\n", "incorrect mixed S3 feature count")
    cli("check", *mixed, "--catalogue", "s3", feature.name, cwd=directory, code=2)
    cli("check", "--catalogue", "s3,private-unknown", feature.name, cwd=directory, code=2)
    cli("run", "--format", "junit", feature.name, cwd=directory, code=1, diagnostic=("undefined",))

    def reject(line, reason):
        cli("check", "--strict", *mixed, feature.name, cwd=directory, code=1,
            diagnostic=(f"objects.feature:{line}", reason))

    for original, invalid, line, reason in (
        ('"report"', '"s3://private-bucket/key"', 5, "S3 binding name"),
        ('"3s"', '"4s"', 5, "S3 wait duration"),
        ("report.json", "private-missing.json", 5, "s3.waitMatch"),
        ("$.body.id", "$.body..private-key", 6, "S3 JSON body field"),
    ):
        feature.write_text(sample.replace(original, invalid, 1), encoding="utf-8")
        reject(line, reason)
    feature.write_text(sample, encoding="utf-8")
    descriptor.write_text(json.dumps(dict(report, metadata={"id": "${unknown}"})), encoding="utf-8")
    reject(5, "define its scenario value")
    del report["sha256From"]
    descriptor.write_text(json.dumps(dict(report, sha256="private-digest")), encoding="utf-8")
    reject(5, "S3 SHA-256 digest")


def check_s3(cli, empty, source, defaults, guided, env):
    ids = check_catalogue(cli, empty, source, defaults, guided, "s3", "redis,postgresql,rabbitmq")
    expected = {"s3.present", "s3.absent"}
    if (source / "internal/s3match").is_dir():
        expected.add("s3.match")
    if (source / "internal/s3match/timeout.go").is_file():
        expected.add("s3.waitMatch")
    if (source / "s3/capture.go").is_file():
        expected.add("s3.capture")
    require(ids == expected, "unexpected S3 forms")
    flags = ("--catalogue", "s3")
    guide = cli("steps", *flags, "--family", "objects", cwd=empty)
    require("s3.New" in guide and "at this instant" in guide, "missing S3 registration or absence guidance")

    # Preflight must reject the unregistered S3 step before any HTTP submission.
    directory = source / "acceptance/s3"
    if (directory / "fixtures/three.json").is_file():
        counts = "7 scenarios, 168 steps"
    elif "s3.capture" in expected:
        counts = "6 scenarios, 92 steps"
    elif "s3.waitMatch" in expected:
        counts = "5 scenarios, 73 steps"
    elif (directory / "fixtures/populated.json").is_file():
        counts = "4 scenarios, 61 steps"
    else:
        counts = "3 scenarios, 43 steps"
    env.update(APP_URL=env["EXAMPLE_URL"], PLAYGROUND_TOKEN="private-payment")
    try:
        cli("run", *flags, cwd=directory, code=2)
        for command in ("check", "run"):
            cli(command, cwd=directory, code=1, diagnostic=("undefined",))
        deferred = tuple(f"{step}: deferred:" for step in sorted(ids))
        for options in ((), ("--strict",)):
            summary = cli("check", *options, *flags, cwd=directory, diagnostic=(*deferred, "registered Go suite"))
            require(summary == f"Checked {counts}.\n", "incomplete S3 corpus")
    finally:
        env.pop("APP_URL")
        env.pop("PLAYGROUND_TOKEN")
    if "s3.capture" in ids:
        check_s3_feature(cli, empty)
    print(f"All {len(ids)} S3 checks and {counts} passed offline before installation, with zero application calls.")


def exercise(server, binary, example, source, env, *, author_tools, storage_tools, messaging_tools, s3_tools):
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
        # The same request counter catches accidental AWS, container credential
        # or instance metadata calls. Never expose the user's AWS profile.
        cli_env = dict(env, AWS_CONFIG_FILE=os.devnull, AWS_SHARED_CREDENTIALS_FILE=os.devnull,
                       AWS_CONTAINER_CREDENTIALS_FULL_URI=url + "/private-credentials",
                       AWS_EC2_METADATA_SERVICE_ENDPOINT=url, AWS_ENDPOINT_URL=url, AWS_ENDPOINT_URL_S3=url)
        result = subprocess.run([binary, *args], cwd=cwd, env=cli_env,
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
        elif isinstance(diagnostic, tuple):
            require(all(part in result.stderr for part in diagnostic), f"{label}: incomplete diagnostic")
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
    snippets = snippet_export(cli("snippets"))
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
        guided = snippet_export(cli("snippets", "--guided", cwd=empty))
        require(guided.keys() == snippets.keys() | {"starter.health", "starter.payment"}
                and "sp-httpclient-status" in guided["httpclient.status"]["prefix"],
                "guided completions lost a step or prefix")
        if storage_tools:
            check_storage_catalogues(cli, empty, source, snippets, guided)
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
        if storage_tools:
            check_storage_feature(cli, example, empty)
            if messaging_tools:
                check_messaging(cli, empty, source, snippets, guided, env)
            if s3_tools:
                check_s3(cli, empty, source, snippets, guided, env)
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


def check_extensions(directory, env, *, storage_tools, messaging_tools, s3_tools):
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
    if storage_tools:
        inventory = passed_tests(directory, env, "-run", "^TestInventoryRecords$", f"{MODULE}/redis")
        require("TestInventoryRecords" in inventory, "missing inventory reader test")
        print("Inventory bindings passed with an independent loopback Redis protocol fixture.")
    if messaging_tools:
        go(directory, env, "get", f"{MODULE}/rabbitmq@{version}")
        go(directory, env, "mod", "verify")
        passed = passed_tests(directory, env, "-run", "^TestRabbitMQCatalogue$", f"{MODULE}/acceptance/rabbitmq")
        require("TestRabbitMQCatalogue" in passed, "missing RabbitMQ registration test")
        print("RabbitMQ registration and example matching passed without a broker.")
    if s3_tools:
        go(directory, env, "get", f"{MODULE}/s3@{version}")
        go(directory, env, "mod", "verify")
        passed = passed_tests(directory, env, "-run", "^TestS3Catalogue$", f"{MODULE}/acceptance/s3")
        require("TestS3Catalogue" in passed, "missing S3 registration test")
        print("S3 registration and example matching passed without an object store.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--revision", help="install a remote full commit SHA instead of the checkout")
    revision = parser.parse_args().revision
    if revision is not None and not re.fullmatch("[0-9a-f]{40}", revision):
        parser.error("--revision requires a full 40-character commit SHA")

    with tempfile.TemporaryDirectory() as tmp:
        directory = Path(tmp)
        env = {k: v for k, v in os.environ.items() if not k.startswith(
            ("STEPPORT_", "AMQP_", "RABBITMQ_", "PLAYGROUND_", "AWS_", "S3_")) and k != "EXAMPLE_URL"}
        env.update(GOWORK="off", GOBIN=str(directory / "bin"))
        binary, example, source = install(directory, env, revision)
        storage_tools = revision is None or (source / "spec/storage.go").is_file()
        messaging_tools = revision is None or (source / "spec/rabbitmq.go").is_file()
        s3_tools = revision is None or (source / "spec/s3.go").is_file()
        with HTTPServer(("127.0.0.1", 0), HealthHandler) as server:
            thread = threading.Thread(target=server.serve_forever)
            thread.start()
            try:
                # --revision also verifies released versions predating the author tools.
                exercise(server, binary, example, source, env, storage_tools=storage_tools, messaging_tools=messaging_tools,
                         s3_tools=s3_tools, author_tools=revision is None or (source / "spec/families.go").is_file())
            finally:
                server.shutdown()
                thread.join()
        check_extensions(directory, env, storage_tools=storage_tools, messaging_tools=messaging_tools, s3_tools=s3_tools)


if __name__ == "__main__":
    main()
