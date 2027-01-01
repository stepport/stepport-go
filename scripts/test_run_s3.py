"""Exercise S3 isolation and cancellation without Docker or AWS."""

from contextlib import redirect_stderr, redirect_stdout
from io import StringIO
import json
import os
from pathlib import Path
import signal
import subprocess
from threading import Barrier
import unittest
from unittest.mock import Mock, call, patch

import run_s3


def result(output="", code=0):
    return subprocess.CompletedProcess([], code, output, "private")


def metric(suite, reads):
    text = f"    S3 attempts GET={reads} injected={suite.injected} PUT={suite.writes}\n"
    return json.dumps({"Action": "output", "Test": suite.test, "Output": text})


def passes(suite):
    return [json.dumps({"Action": "pass", "Test": suite.test + "/" + case}) for case in suite.cases] + [
        metric(suite, suite.reads.start), json.dumps({"Action": "pass", "Test": suite.test}), '{"Action":"pass"}']


def journal(bank, amounts=(1250, 9999)):
    requests = []
    for i, amount in enumerate(amounts):
        headers = {"X-Correlation-ID": f"fa000000-0000-4000-8000-00000000000{i}"}
        request = {"method": "GET", "url": "/customers/" + run_s3.CUSTOMER, "headers": headers}
        if bank:
            headers["Content-Type"] = "application/json"
            body = {"customerId": run_s3.CUSTOMER, "amount": amount, "currency": "BRL"}
            request.update(method="POST", url="/authorizations", body=json.dumps(body))
        requests.insert(0, {"id": str(i), "request": request, "wasMatched": True, "stubMapping": {"id": "matched"},
                            "response": {"status": 200}, "responseDefinition": {"status": 200}})
    return {"requests": requests, "meta": {"total": len(requests)}}


class S3Test(unittest.TestCase):
    def test_no_ambient_settings(self):
        for key in ("AWS_ENDPOINT_URL", "AWS_ENDPOINT_URL_S3", "PLAYGROUND_S3_PREFIX", "S3_READER_SECRET",
                    "PEER_S3_ENDPOINT", "PEER_S3_PREFIX", "PEER_S3_SETUP_SECRET"):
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
                run_s3.check_journals([1, 2], run_s3.REPORTS.payments)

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

    def test_delayed_journals_require_the_third_payment_once(self):
        expected = (1250, 9999, 2000)
        for amounts in (expected, expected[:-1], expected + (2000,), (1250, 2000, 9999)):
            replies = [json.dumps(journal(bank, amounts)) for bank in (False, True)]
            with patch("run_s3.probe", side_effect=replies):
                if amounts == expected:
                    run_s3.check_journals([1, 2], run_s3.DELAYED.payments)
                else:
                    with self.assertRaisesRegex(RuntimeError, "expected 3"):
                        run_s3.check_journals([1, 2], run_s3.DELAYED.payments)

    def test_complete_inventory(self):
        for suite, other in ((run_s3.REPORTS, run_s3.DELAYED), (run_s3.DELAYED, run_s3.FAULTS),
                             (run_s3.FAULTS, run_s3.REPORTS)):
            lines = passes(suite)
            run_s3.verify_tests(result("\n".join(lines)), suite)
            for bad in (lines[:-1], lines[1:], lines[:1] + lines, passes(other), lines + ["private"],
                        ['{"Action":"pass","Test":["private"]}'] + lines,
                        ['{"Action":"private"}'] + lines, ['{"Action":["private"]}'] + lines,
                        ['{"Action":"fail","Action":"pass","Test":"private"}'] + lines,
                        ['{"Action":"skip"}'] + lines, ['{"Action":"fail","Test":"private"}'] + lines):
                with self.assertRaises(RuntimeError) as ctx:
                    run_s3.verify_tests(result("\n".join(bad)), suite)
                self.assertNotIn("private", str(ctx.exception))
            with self.assertRaises(RuntimeError):
                run_s3.verify_tests(result("\n".join(lines), 1), suite)

    def test_attempt_counts(self):
        for suite, low, high in ((run_s3.REPORTS, 33, 40), (run_s3.DELAYED, 19, 26), (run_s3.FAULTS, 16, 16)):
            lines = passes(suite)

            def verify(*metrics):
                return run_s3.verify_tests(result("\n".join([*lines[:-3], *metrics, *lines[-2:]])), suite)

            entry = metric(suite, low)
            self.assertEqual(verify(entry), low)
            self.assertEqual(verify(metric(suite, high)), high)
            for invalid in ((), (entry, entry), (metric(suite, low - 1),), (metric(suite, high + 1),),
                            (entry.replace("PUT=", "PUT=9"),), (entry.replace("injected=", "injected=2"),),
                            (entry.replace(suite.test, suite.test + "/private"),),
                            (entry.replace("GET=", "GET=private"),), (entry, entry.replace("GET=", "GET=private"))):
                with self.assertRaises(RuntimeError) as ctx:
                    verify(*invalid)
                self.assertNotIn("private", str(ctx.exception))

    def test_failure_classification_hides_raw_diagnostics(self):
        for name, expected in (("private", "package"), ("TestS3Faults/deny", "TestS3Faults/deny")):
            for action in ("fail", "skip"):
                output = json.dumps({"Action": "output", "Output": "private", "Test": name})
                failure = json.dumps({"Action": action, "Test": name, "Output": "private"})
                with self.assertRaises(RuntimeError) as ctx:
                    run_s3.verify_tests(result(output + "\n" + failure, 1), run_s3.FAULTS)
                self.assertEqual(str(ctx.exception), f"S3 check {action}: {expected}")

    def test_independent_projects(self):
        self.exercise()

    def test_external_interrupt_during_partial_teardown(self):
        with (patch("run_s3.run_project"), patch("run_s3.run_faults") as faults,
              patch("run_s3.check_contract_fixtures"), patch("run_s3.probe"),
              patch("run_s3.port", return_value=1234), patch.dict(os.environ, {}, clear=True),
              patch("subprocess.run", return_value=result()), redirect_stdout(StringIO()),
              patch("run_s3.check_removed", side_effect=KeyboardInterrupt) as removed,
              self.assertRaises(KeyboardInterrupt)):
            run_s3.run(Path("fixture"))
        removed.assert_called_once()
        faults.assert_not_called()

    def test_project_cleanup(self):
        for target in range(1, 6):
            for failure, error in (
                ("up", RuntimeError), ("timeout", TimeoutError), ("cancel-up", KeyboardInterrupt),
                ("test", RuntimeError), ("test-timeout", TimeoutError), ("cancel-test", KeyboardInterrupt),
            ):
                if target == 3 and "test" in failure:
                    continue  # Partial startup exercises only the fixture.
                with self.subTest(target=target, failure=failure):
                    self.exercise(target, failure, error)

    def exercise(self, target=0, failure=None, error=None):
        calls = []
        stacks = []
        simultaneous = Barrier(2, timeout=5)
        suites = (run_s3.REPORTS, run_s3.DELAYED, None, run_s3.FAULTS, run_s3.FAULTS)

        def invoke(args, **options):
            calls.append(args)
            if args[:2] == ["docker", "compose"]:
                self.assertNotIn("input", options)
                self.assertNotIn("-", args)
                if "up" in args:
                    stacks.append(options["env"])
                    self.assertEqual("s3" in args, len(stacks) == 3)
                    if len(stacks) == target:
                        if failure == "up":
                            return result("private", 1)
                        if failure == "timeout":
                            raise subprocess.TimeoutExpired(args, 1, "private")
                        if failure == "cancel-up":
                            run_s3.cancel_run(signal.SIGTERM, None)
                if "port" in args:
                    offset = ("playground", "s3", "customer", "bank").index(args[-2])
                    return result(f"127.0.0.1:{1000 + 10 * len(stacks) + offset}")
            if args[0] == "go":
                env = options["env"]
                index = [s["PLAYGROUND_S3_PREFIX"] for s in stacks].index(env["S3_PREFIX"])
                suite = suites[index]
                self.assertIn(f"^{suite.test}$", args)
                self.assertIn("-timeout=60s", args)
                self.assertEqual(options["timeout"], 240)
                self.assertNotIn(stacks[index]["PLAYGROUND_S3_WRITER_SECRET"], env.values())
                if suite == run_s3.FAULTS:
                    peer = 4 if index == 3 else 3
                    self.assertEqual(env["PEER_S3_PREFIX"], stacks[peer]["PLAYGROUND_S3_PREFIX"])
                    self.assertEqual(env["S3_PREFIX"][:-2], env["PEER_S3_PREFIX"][:-2])
                    self.assertEqual(env["PEER_S3_ENDPOINT"], f"http://127.0.0.1:{1011 + 10 * peer}")
                    for key, value in stacks[peer].items():
                        if key.endswith(("_TOKEN", "_SECRET")):
                            self.assertNotIn(value, env.values())
                    simultaneous.wait()
                if index + 1 == target:
                    if failure == "cancel-test":
                        run_s3.cancel_run(signal.SIGTERM, None)
                    if failure == "test-timeout":
                        raise subprocess.TimeoutExpired(args, 1, "private")
                    return result('{"Action":"fail","Test":"private"}', 1)
                return result("\n".join(passes(suite)))
            return result()

        output = StringIO()
        with (patch.dict(os.environ, {}, clear=True), patch("run_s3.check_contract_fixtures") as fixtures,
              patch("subprocess.run", side_effect=invoke), patch("run_s3.probe"),
              patch("run_s3.time.monotonic", side_effect=[0, 1, 2, 5, 6, 10]),
              patch("signal.raise_signal", side_effect=lambda sig: run_s3.cancel_run(sig, None)) as interrupt,
              patch("run_s3.check_journals") as journals, redirect_stdout(output), redirect_stderr(output)):
            if failure:
                with self.assertRaises(error) as ctx:
                    run_s3.run(Path("fixture"))
                self.assertNotIn("private", str(ctx.exception))
            else:
                run_s3.run(Path("fixture"))
                interrupt.assert_called_once_with(signal.SIGTERM)
                self.assertEqual(journals.call_args_list, [
                    call((1012, 1013)), call((1012, 1013), (1250, 9999)),
                    call((1022, 1023)), call((1022, 1023), (1250, 9999, 2000)),
                    call((1042, 1043)), call((1052, 1053)),
                    call((1042, 1043), (1250, 9999, 2000)), call((1052, 1053), (1250, 9999, 2000)),
                ])
                self.assertRegex(output.getvalue(), r"TestS3Reports .*in 1\.00s")
                self.assertRegex(output.getvalue(), r"TestS3Delayed .*in 3\.00s")
                self.assertRegex(output.getvalue(), r"TestS3Faults .*in 4\.00s")
                for gets, injected, puts in ((33, 1, 5), (19, 0, 2), (32, 0, 12)):
                    self.assertIn(f"{gets} GET attempts ({injected} injected before dispatch), "
                                  f"{puts} writer PUT attempts", output.getvalue())
        fixtures.assert_called_once_with(Path("fixture"))
        self.assertNotIn("private", output.getvalue())
        starts = [i for i, args in enumerate(calls) if "up" in args]
        expected = 5 if target == 4 and "test" in failure else target or 5
        self.assertEqual(len(starts), expected)
        self.assertEqual(len({calls[i][3] for i in starts}), len(starts))
        self.assertEqual(len({s["PLAYGROUND_S3_PREFIX"] for s in stacks}), len(stacks))
        secrets = [v for s in stacks for k, v in s.items() if k.endswith(("_TOKEN", "_SECRET"))]
        self.assertEqual(len(set(secrets)), 5 * len(stacks))
        for secret in secrets:
            self.assertNotIn(secret, output.getvalue())
        # Both fault projects stay up during the probes and unwind in reverse order.
        active = []
        for index, args in enumerate(calls):
            if "up" in args:
                self.assertEqual(len(active), 1 if len(starts) == 5 and index == starts[4] else 0)
                active.append(args[3])
            if "down" not in args:
                continue
            project = active.pop()
            self.assertRegex(project, "^stepport-s3-[0-9a-f]{32}$")
            down, *checks = calls[index:index + 4]
            self.assertEqual(down[3], project)
            self.assertEqual(down[-4:], ["down", "--volumes", "--rmi", "local"])
            self.assertEqual([c[1] for c in checks], ["container", "network", "volume"])
            for command in checks:
                self.assertIn("label=com.docker.compose.project=" + project, command)
        self.assertFalse(active)
