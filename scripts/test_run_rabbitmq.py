"""Exercise the RabbitMQ runner without Docker, Git or network access."""

from io import StringIO
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import run_warehouse
from run_rabbitmq import BROKER, ROOT, run, run_project


PORTS = {"playground": 3010, "bank": 3011, "customer": 3012, "rabbitmq": 3013}
ENTRY = "rabbitmq authorization payment_id=76392685-759b-4f98-a75f-15cdb9eba1b6 outcome="


def events(name, failure):
    results = [{"Action": "pass", "Test": name, "Output": "127.0.0.1:3013"}]
    command_tests = {
        "TestPublisher": ("stock", "unbound", "denied"),
        "TestPublishOutcome": ("timeout", "loss"),
        "TestRefunds": ("P92", "P93", "P94", "P95", "P96", "P97", "P98", "ineffective", "extraEffect",
                        "wrongReason", "missingBinding", "runaway"),
    }
    for case in command_tests.get(name, ()):
        results.append({"Action": "pass", "Test": name + "/" + case})
    if name == "TestRefunds" and failure == "missing-retry":
        results.pop()
    if name == "TestReplay":
        for case in ("P87", "P88", "P89", "P90", "P91", "missing", "unrelated",
                     "duplicate", "changed", "ambiguous"):
            results.append({"Action": "pass", "Test": name + "/" + case})
        if failure == "missing-control":
            results.pop()
    if name == "TestPaymentEvents":
        for case in ("P86", "wrongRoute", "wrongTrace", "wrongPayload", "notReady", "late"):
            results.append({"Action": "pass", "Test": name + "/" + case})
        if failure == "missing":
            results.pop()
        if failure == "duplicate":
            results.append(results[-1])
        if failure in ("skip", "extra"):
            results.append({"Action": "skip" if failure == "skip" else "pass", "Test": name + "/other"})
    return "\n".join(json.dumps(result) for result in results)


class RabbitMQRunnerTest(unittest.TestCase):
    def test_verify_inputs_before_starting_services(self):
        with tempfile.TemporaryDirectory() as temporary, patch("subprocess.run") as process:
            directory = Path(temporary)
            (directory / "contracts").mkdir()
            (directory / "rabbitmq").mkdir()
            for name in ("payments.json", "examples.json"):
                (directory / "contracts" / name).write_bytes((ROOT / "acceptance/fixtures/contracts" / name).read_bytes())
            spec = json.loads((ROOT / "spec/rabbitmq-review.json").read_bytes())
            example = {key: spec[key] for key in ("version", "status", "protocol")}
            example.update(spec["messages"])
            record = (ROOT / "acceptance/fixtures/rabbitmq/redelivered.json").read_text(encoding="utf-8")
            example["redelivery"] = json.loads(record.replace("${commandId}", example["refund"]["properties"]["messageId"])
                                               .replace("${eventPaymentId}", example["refund"]["body"]["paymentId"]))
            contract = directory / "contracts/rabbitmq-examples.json"
            dockerfile = directory / "rabbitmq/Dockerfile"
            dockerfile.write_text("FROM rabbitmq:latest")
            contract.write_text(json.dumps(example))
            with self.assertRaisesRegex(RuntimeError, "image"):
                run(directory)
            dockerfile.write_text("FROM " + BROKER)
            for change in (dict(protocol="other"), dict(authorization={}), dict(refund={}), dict(redelivery={})):
                contract.write_text(json.dumps(example | change))
                with self.assertRaisesRegex(RuntimeError, "contract"):
                    run(directory)
            process.assert_not_called()
            contract.write_text(json.dumps(example))
            with patch("run_rabbitmq.run_project") as project, patch("run_rabbitmq.run_warehouse") as external:
                run(directory)
                external.assert_called_once_with()
                self.assertEqual([call.kwargs["reference"] for call in project.call_args_list], [True, False, True])

    def test_isolated_projects_and_accounts(self):
        projects, secrets = set(), set()
        for reference in (True, False, True):
            stack, tests, project = self.exercise(reference)
            projects.add(project)
            run_id = stack["PLAYGROUND_RABBITMQ_RUN_ID"]
            self.assertRegex(run_id, r"^[0-9a-f]{32}$")
            self.assertEqual(stack["PLAYGROUND_RABBITMQ_REFERENCE"], "on" if reference else "off")
            for service in PORTS:
                self.assertEqual(stack[service.upper() + "_PORT"], "0")
            self.assertEqual(list(tests), ["TestIndependentBroker", "TestReplay", "TestPaymentEvents"] if reference
                             else ["TestNoBinding"])
            token = stack["PLAYGROUND_TOKEN"]
            secrets.update((token, run_id))
            expected = {"PLAYGROUND_TOKEN": token}
            for role in ("APP", "OBSERVER", "REFERENCE", "COMMAND", "PROVISIONER", "DEAD"):
                password = stack["PLAYGROUND_RABBITMQ_" + role + "_PASSWORD"]
                self.assertRegex(password, r"^[0-9a-f]{64}$")
                secrets.add(password)
                if reference and role in ("APP", "OBSERVER", "REFERENCE"):
                    expected[f"RABBITMQ_{role}_URL"] = f"amqp://{role.lower()}:{password}@127.0.0.1:3013/run-{run_id}"
            if reference:
                self.assertEqual(tests["TestIndependentBroker"], expected)
            expected.update(APP_URL="http://127.0.0.1:3010", BANK_URL="http://127.0.0.1:3011",
                            CUSTOMER_URL="http://127.0.0.1:3012")
            if reference:
                self.assertEqual(tests["TestReplay"], expected)
            self.assertEqual(tests["TestPaymentEvents" if reference else "TestNoBinding"], expected)
        self.assertEqual(len(projects), 3)
        self.assertEqual(len(secrets), 24)

    def test_cleanup_redaction_and_exact_results(self):
        for failure in ("up", "start-timeout", "go-timeout", "interrupt", "go", "token", "url",
                        "missing", "missing-control", "duplicate", "extra", "skip", "leftovers", "external", "multiple", "out-of-range"):
            with self.subTest(failure=failure):
                self.exercise(True, failure)
        for failure in ("missing-log", "duplicate-log", "mixed-log", "go-timeout"):
            with self.subTest(failure=failure):
                self.exercise(False, failure)

    def test_commands(self):
        stack, tests, _ = self.exercise(True, commands=True)
        self.assertEqual(list(tests), ["TestPublishOutcome", "TestDeadLetterLoss", "TestPublisher", "TestRefunds"])
        for name, env in tests.items():
            self.assertIn("RABBITMQ_COMMAND_URL", env)
            self.assertNotIn("RABBITMQ_APP_URL", env)
            self.assertNotIn("RABBITMQ_DEAD_URL", env)
            key = "PLAYGROUND_RABBITMQ_TEST_TOKEN"
            self.assertRegex(stack[key], r"^[0-9a-f]{64}$")
            self.assertEqual(env.get(key), stack[key] if name == "TestRefunds" else None)
        for failure in ("missing-retry", "missing-dlq", "extra-retry", "worker-token", "interrupt"):
            with self.subTest(failure=failure):
                self.exercise(True, failure, commands=True)

    def exercise(self, reference, failure=None, *, commands=False):
        overrides = dict(PLAYGROUND_TOKEN="external", STEPPORT_HTTPCLIENT__BASEURL="external",
                         COMPOSE_PROJECT_NAME="external", RABBITMQ_OBSERVER_URL="external",
                         AMQP_URL="external", PLAYGROUND_RABBITMQ_APP_PASSWORD="external", REDIS_ADDR="external")
        tests = {}

        def command(args, *, cwd=None, env, timeout, **kwargs):
            self.assertGreater(timeout, 0)
            self.assertNotIn("external", env.values())
            if (failure == "start-timeout" and "up" in args) or (failure == "go-timeout" and args[0] == "go"):
                raise subprocess.TimeoutExpired(args, timeout, b"private", b"private")
            if args[0] == "go":
                if failure == "interrupt":
                    raise KeyboardInterrupt
                self.assertEqual(cwd, ROOT)
                self.assertIn("-race", args)
                self.assertIn("-tags=acceptance", args)
                name = args[args.index("-run") + 1].strip("^$")
                tests[name] = env.copy()
                output = env["PLAYGROUND_TOKEN"] if failure == "token" else events(name, failure)
                if failure == "worker-token" and name == "TestRefunds":
                    output = env["PLAYGROUND_RABBITMQ_TEST_TOKEN"]
                error = env["RABBITMQ_OBSERVER_URL"] if failure == "url" else "127.0.0.1:3013"
                return subprocess.CompletedProcess(args, int(failure == "go"), output, error)
            if args[1] != "compose":
                return subprocess.CompletedProcess(args, 0, "stale" if failure == "leftovers" else "", "")
            self.assertIn("compose.rabbitmq.yaml", args)
            output = ""
            if "port" in args:
                output = {"external": "0.0.0.0:3010", "multiple": "127.0.0.1:1\n127.0.0.1:2",
                          "out-of-range": "127.0.0.1:65536"}.get(failure, f"127.0.0.1:{PORTS[args[-2]]}")
            if "list_queues" in args[-1]:
                output = json.dumps([dict(name="payment.refunds", messages=int(failure == "extra-retry"), consumers=1),
                                     dict(name="payment.refunds.dead", messages=0 if failure == "missing-dlq" else 9, consumers=0),
                                     dict(name="payment.command.reference", messages=1, consumers=0)])
            if "logs" in args:
                outcomes = {"missing-log": [], "duplicate-log": ["unroutable"] * 2,
                            "mixed-log": ["confirmed", "unroutable"]}.get(failure, ["unroutable"])
                output = "\n".join(ENTRY + outcome for outcome in outcomes)
            return subprocess.CompletedProcess(args, int(failure == "up" and "up" in args), output, "private")

        with patch.dict(os.environ, overrides, clear=True), patch("subprocess.run", side_effect=command) as calls, \
                patch("sys.stdout", new_callable=StringIO) as output, patch("sys.stderr", new_callable=StringIO) as errors:
            if failure:
                expected = {"go": subprocess.CalledProcessError, "interrupt": KeyboardInterrupt,
                            "start-timeout": subprocess.TimeoutExpired, "go-timeout": subprocess.TimeoutExpired}
                with self.assertRaises(expected.get(failure, RuntimeError)) as caught:
                    run_project(Path("stack"), reference=reference, commands=commands)
                if isinstance(caught.exception, subprocess.TimeoutExpired):
                    self.assertIsNone(caught.exception.stdout)
                    self.assertIsNone(caught.exception.stderr)
            else:
                run_project(Path("stack"), reference=reference, commands=commands)
        docker_commands = [c.args[0] for c in calls.call_args_list if c.args[0][:2] == ["docker", "compose"]]
        projects = {cmd[cmd.index("-p") + 1] for cmd in docker_commands}
        self.assertEqual(len(projects), 1)
        self.assertIn("up", docker_commands[0])
        self.assertEqual(docker_commands[-1][-4:], ["down", "--volumes", "--rmi", "local"])
        stack = calls.call_args_list[0].kwargs["env"]
        logs = output.getvalue() + errors.getvalue() + str([c.args for c in calls.call_args_list])
        if failure:
            logs += str(caught.exception)
        for secret in ("private", "127.0.0.1:", "amqp://", stack["PLAYGROUND_TOKEN"],
                       stack["PLAYGROUND_RABBITMQ_RUN_ID"], stack["PLAYGROUND_RABBITMQ_OBSERVER_PASSWORD"],
                       stack.get("PLAYGROUND_RABBITMQ_TEST_TOKEN", "private")):
            self.assertNotIn(secret, logs)
        return stack, tests, projects.pop()


class WarehouseRunnerTest(unittest.TestCase):
    def test_broker_is_disposable_and_accounts_are_scoped(self):
        definitions, scopes = run_warehouse.topology()
        self.assertNotEqual(scopes[0][0], scopes[1][0])
        self.assertEqual(6, len({user["password"] for user in definitions["users"]}))
        self.assertEqual(6, len(definitions["permissions"]))
        for host, roles in scopes:
            for role, (user, password) in roles.items():
                grant, = [p for p in definitions["permissions"] if p["user"] == user]
                self.assertEqual(grant["vhost"], host)
                self.assertRegex(password, "^[a-f0-9]{64}$")
                if role == "observer":
                    self.assertNotRegex("warehouse.commands", grant["write"])
                if role == "command":
                    self.assertNotRegex("stock.reservations", grant["read"])
        service = run_warehouse.service()
        self.assertEqual(service["ports"], ["127.0.0.1:0:5672"])
        self.assertEqual(service["image"], BROKER)
        self.assertTrue(service["tmpfs"])
        for user in definitions["users"]:
            self.assertNotIn(user["password"], json.dumps(service))

    def test_exact_case_list_and_safe_diagnostics(self):
        passed = [dict(Test=name, Action="pass", Elapsed=1.0) for name in
                  ["TestWarehouse", *("TestWarehouse/" + case for case in run_warehouse.CASES)]]

        def verify(rows, error="", code=0):
            data = "\n".join(map(json.dumps, rows))
            return run_warehouse.verify_output(subprocess.CompletedProcess([], code, data, error), ["private"])

        self.assertEqual(len(verify(passed)), 15)
        for rows in (passed[:-1], passed * 2, passed + [dict(Test="other", Action="pass")],
                     passed + [dict(Test="other", Action="fail")], passed + [dict(Action="skip")]):
            with self.assertRaises(RuntimeError):
                verify(rows)
        with self.assertRaises(RuntimeError):
            verify(passed, code=1)
        for secret in ("private", *run_warehouse.PRIVATE):
            with self.assertRaises(RuntimeError) as failure:
                verify(passed, error=secret)
            self.assertNotIn(secret, str(failure.exception))

    def test_cleanup_on_interruption_and_invalid_ports(self):
        for output in (KeyboardInterrupt(), subprocess.TimeoutExpired([], 1, "private"),
                       "0.0.0.0:1234", "127.0.0.1:65536", "127.0.0.1:1\n127.0.0.1:2"):
            with self.subTest(output=type(output)), tempfile.TemporaryDirectory() as folder:
                calls = []

                def command(args, **kwargs):
                    calls.append(args)
                    if "up" in args and isinstance(output, BaseException):
                        raise output
                    return subprocess.CompletedProcess(args, 0, output if "port" in args else "", "")

                with patch("subprocess.run", side_effect=command):
                    expected = KeyboardInterrupt if isinstance(output, KeyboardInterrupt) else RuntimeError
                    with self.assertRaises(expected) as error:
                        run_warehouse.run_stacks(Path(folder) / "consumer", {})
                self.assertNotIn("private", str(error.exception))
                self.assertEqual(calls[-4][-2:], ["down", "--volumes"])
                self.assertEqual([args[1] for args in calls[-3:]], ["container", "network", "volume"])
                for args in calls[-3:]:
                    self.assertIn("label=com.docker.compose.project=" + calls[0][3], args)

    def test_cleanup_rejects_leftovers(self):
        clean = subprocess.CompletedProcess([], 0, "", "")
        stale = subprocess.CompletedProcess([], 0, "private", "")
        for n in range(3):
            with patch("subprocess.run", side_effect=[clean] * n + [stale]):
                with self.assertRaisesRegex(RuntimeError, "removal"):
                    run_warehouse.check_removed("project", {})
