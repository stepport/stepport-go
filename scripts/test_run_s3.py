"""Exercise S3 isolation and cancellation without Docker or AWS."""

from contextlib import redirect_stdout
from io import StringIO
import json
import os
from pathlib import Path
import signal
import subprocess
import unittest
from unittest.mock import Mock, patch

import run_s3


def result(output="", code=0):
    return subprocess.CompletedProcess([], code, output, "private")


def passes():
    return [json.dumps({"Action": "pass", "Test": run_s3.TEST + "/" + case}) for case in run_s3.CASES] + [
        json.dumps({"Action": "pass", "Test": run_s3.TEST})]


def journal(bank):
    requests = []
    for i, amount in enumerate((1250, 9999)):
        headers = {"X-Correlation-ID": f"fa000000-0000-4000-8000-00000000000{i}"}
        request = {"method": "GET", "url": "/customers/" + run_s3.CUSTOMER, "headers": headers}
        if bank:
            headers["Content-Type"] = "application/json"
            body = {"customerId": run_s3.CUSTOMER, "amount": amount, "currency": "BRL"}
            request.update(method="POST", url="/authorizations", body=json.dumps(body))
        requests.insert(0, {"id": str(i), "request": request, "wasMatched": True, "stubMapping": {"id": "matched"},
                            "response": {"status": 200}, "responseDefinition": {"status": 200}})
    return {"requests": requests, "meta": {"total": 2}}


class S3Test(unittest.TestCase):
    def test_no_ambient_settings(self):
        for key in ("AWS_ENDPOINT_URL", "AWS_ENDPOINT_URL_S3", "PLAYGROUND_S3_PREFIX", "S3_READER_SECRET"):
            with patch.dict(os.environ, {key: "private"}, clear=True):
                with self.assertRaisesRegex(ValueError, "overrides"):
                    run_s3.environments()
        keys = ("AWS_ACCESS_KEY_ID", "AWS_PROFILE", "PLAYGROUND_TOKEN", "STEPPORT_HTTP_BASEURL",
                "BANK_PORT", "CUSTOMER_PORT", "APP_URL", "COMPOSE_FILE", "COMPOSE_PROJECT_NAME", "BANK_TIMEOUT")
        ambient = dict.fromkeys(keys, "private") | {"GOWORK": "/external/go.work"}
        with patch.dict(os.environ, ambient, clear=True):
            stack, tests = run_s3.environments()
            self.assertNotEqual(stack["PLAYGROUND_S3_PREFIX"], run_s3.environments()[0]["PLAYGROUND_S3_PREFIX"])
        self.assertEqual(tests["GOWORK"], "off")
        self.assertNotIn("private", (*stack.values(), *tests.values()))
        self.assertEqual(stack["COMPOSE_DISABLE_ENV_FILE"], "1")
        self.assertEqual(stack["BANK_TIMEOUT"], "2s")
        self.assertTrue(all(stack[k + "_PORT"] == "0" for k in ("CUSTOMER", "BANK", "PLAYGROUND")))
        self.assertRegex(tests["S3_PREFIX"], "^runs/[0-9a-f]{32}/$")
        self.assertEqual(tests["S3_PREFIX"], stack["PLAYGROUND_S3_PREFIX"])
        self.assertNotIn(stack["PLAYGROUND_S3_WRITER_SECRET"], tests.values())
        for key in ("S3_READER_SECRET", "S3_SETUP_SECRET", "S3_CLEANUP_SECRET"):
            self.assertEqual(stack["PLAYGROUND_" + key], tests[key])
        secrets = [v for k, v in stack.items() if k.endswith(("_SECRET", "_TOKEN"))]
        self.assertEqual(len(set(secrets)), 5)
        for value in secrets:
            self.assertRegex(value, "^[0-9a-f]{64}$")

    def test_single_loopback_port(self):
        for address in ("0.0.0.0:1234", "localhost:1234", "127.0.0.1:0", "127.0.0.1:65536",
                        "127.0.0.1:1\n127.0.0.1:2", "127.0.0.1:80/private"):
            with self.assertRaisesRegex(RuntimeError, "loopback"):
                run_s3.port(Mock(return_value=address), "s3")

    def test_empty_enabled_journals(self):
        empty = {"requests": [], "meta": {"total": 0}, "requestJournalDisabled": False}
        for invalid in (empty | {"requestJournalDisabled": True}, empty | {"requests": ["private"]},
                        empty | {"meta": {"total": 1}}, {}, None):
            with patch("run_s3.probe", side_effect=[json.dumps(empty), json.dumps(invalid)]):
                with self.assertRaisesRegex(RuntimeError, "expected 0"):
                    run_s3.check_journals([1, 2])

    def test_correlated_payments_only(self):
        def check(customer, bank):
            with patch("run_s3.probe", side_effect=[json.dumps(customer), json.dumps(bank)]):
                run_s3.check_journals([1, 2], run_s3.PAYMENTS)

        check(journal(False), journal(True))
        for change in (
            lambda c, b: c.append(c[0]),
            lambda c, b: c[0]["request"].update(url="/private"),
            lambda c, b: c[0]["request"]["headers"].update(Authorization="private"),
            lambda c, b: c.reverse(),
            lambda c, b: b[0].update(wasMatched=False),
            lambda c, b: b[0].update(id=b[1]["id"]),
            lambda c, b: b[0]["response"].update(status=404),
            lambda c, b: b[0]["request"].update(body="private"),
            lambda c, b: b[0]["request"].update(body=b[1]["request"]["body"]),
            lambda c, b: b[0]["request"]["headers"].update({"x-correlation-id": "private"}),
            lambda c, b: b[0]["request"]["headers"].update({"Idempotency-Key": "private"}),
        ):
            customer, bank = journal(False), journal(True)
            change(customer["requests"], bank["requests"])
            with self.assertRaisesRegex(RuntimeError, "expected 2") as ctx:
                check(customer, bank)
            self.assertNotIn("private", str(ctx.exception))

    def test_complete_inventory(self):
        lines = passes()
        run_s3.verify_tests(result("\n".join(lines)))
        for bad in (lines[:-1], lines[1:], lines + lines[:1], lines + ["private"],
                    lines + ['{"Action":"skip"}'], lines + ['{"Action":"fail","Test":"private"}']):
            with self.assertRaises(RuntimeError) as ctx:
                run_s3.verify_tests(result("\n".join(bad)))
            self.assertNotIn("private", str(ctx.exception))
        with self.assertRaises(RuntimeError):
            run_s3.verify_tests(result("\n".join(lines), 1))

    def test_project_cleanup(self):
        for failure in (None, "up", "timeout", "cancel", "test"):
            with self.subTest(failure=failure):
                self.exercise(failure)

    def exercise(self, failure):
        calls = []

        def invoke(args, **options):
            calls.append(args)
            if args[:2] == ["docker", "compose"]:
                self.assertNotIn("input", options)
                self.assertNotIn("-", args)
                if "up" in args:
                    if failure == "up":
                        return result("private", 1)
                    if failure == "timeout":
                        raise subprocess.TimeoutExpired(args, 1, "private")
                    if failure == "cancel":
                        run_s3.cancel_run(signal.SIGTERM, None)
                if "port" in args:
                    return result("127.0.0.1:1234")
            if args[0] == "go":
                self.assertNotIn("PLAYGROUND_S3_WRITER_SECRET", options["env"])
                self.assertIn("^TestS3Reports$", args)
                return result("private" if failure == "test" else "\n".join(passes()))
            return result()

        output = StringIO()
        with (patch.dict(os.environ, {}, clear=True), patch("run_s3.check_contract_fixtures"),
              patch("subprocess.run", side_effect=invoke), patch("run_s3.probe"),
              patch("run_s3.check_journals") as journals, redirect_stdout(output)):
            if failure:
                expected = {"cancel": KeyboardInterrupt, "timeout": TimeoutError}.get(failure, RuntimeError)
                with self.assertRaises(expected) as ctx:
                    run_s3.run(Path("fixture"))
                self.assertNotIn("private", str(ctx.exception))
            else:
                run_s3.run(Path("fixture"))
                self.assertEqual(journals.call_count, 2)
                journals.assert_called_with((1234, 1234), (1250, 9999))
        self.assertNotIn("private", output.getvalue())
        project = calls[0][3]
        self.assertRegex(project, "^stepport-s3-[0-9a-f]{32}$")
        self.assertEqual(calls[-4][3], project)
        self.assertEqual(calls[-4][-4:], ["down", "--volumes", "--rmi", "local"])
        self.assertEqual([c[1] for c in calls[-3:]], ["container", "network", "volume"])
        for command in calls[-3:]:
            self.assertIn("label=com.docker.compose.project=" + project, command)
