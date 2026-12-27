"""Exercise the Compose handoff without starting services."""

from io import StringIO
import json
import os
from pathlib import Path
import subprocess
import unittest
from unittest.mock import patch

from run_payment import ROOT, check_coverage, check_dependency_failures, passed_tests, replacement_port, run


BASE = ["TestPaymentInventory/base/@P01", "TestPaymentInventory/notifications/@P14",
        "TestAuthorization/@P01", "TestAuthorization/@P01#01"]
NOTIFICATIONS = ["TestNotifications/@P14"]


def collision(project, service, port=32772):
    return ("Error response from daemon: failed to set up container networking: "
            f"driver failed programming external connectivity on endpoint {project}-{service}-1 "
            "(abc123): error while calling RootlessKit PortManager.AddPort(): "
            f"listen tcp4 127.0.0.1:{port}: bind: address already in use\n")


class PaymentRunnerTest(unittest.TestCase):
    def test_isolated_pilots_require_all_three_suites(self):
        pilots = ["TestAttemptPilotLive", "TestCapturePilotLive", "TestResponsePilotLive"]
        for names in (pilots, pilots[:2], pilots + pilots[:1]):
            def command(args, *, cwd, env, **kwargs):
                if args[0] == "docker":
                    self.assertNotIn("compose.notifications.yaml", args)
                    return subprocess.CompletedProcess(args, 0, stdout="127.0.0.1:12345")
                self.assertEqual(args[:5], ["go", "test", "-p", "1", "-race"])
                self.assertEqual(args[-3:], ["PilotLive$", "./httpmock", "./httpclient"])
                self.assertEqual(env["STEPPORT_PILOTS"], "1")
                self.assertEqual(env["APP_URL"], "http://127.0.0.1:12345")
                self.assertNotIn("STEPPORT_HTTPCLIENT__BASEURL", env)
                self.assertNotIn("NOTIFICATION_URL", env)
                events = [json.dumps({"Action": "pass", "Test": name}) for name in names]
                return subprocess.CompletedProcess(args, 0, stdout="\n".join(events))

            with self.subTest(names=names), patch.dict(os.environ, STEPPORT_HTTPCLIENT__BASEURL="unused",
                                                       NOTIFICATION_URL="unused"), \
                    patch("run_payment.subprocess.run", side_effect=command) as process:
                if names == pilots:
                    run(Path("playground"), pilots=True)
                else:
                    with self.assertRaisesRegex(RuntimeError, "three HTTP pilots"):
                        run(Path("playground"), pilots=True)
                self.assertIn("down", process.call_args.args[0])

    def test_lesson_checks_every_selection_before_running_and_cleans_up(self):
        cli = str(Path("consumer module/bin/stepport").resolve())
        targets = [
            ["--tags", "@P01", "features/authorization.feature"],
            ["--tags", "@P16", "features/lifecycle.feature"],
            ["../examples/payments/retry.feature"],
        ]
        for fail in (None, 2, 5):
            calls = []

            def command(args, *, cwd, env, **kwargs):
                if args[0] == "docker":
                    self.assertNotIn("compose.notifications.yaml", args)
                    return subprocess.CompletedProcess(args, 0, stdout="127.0.0.1:12345")
                self.assertEqual(args[0], cli)
                self.assertEqual(cwd, ROOT / "acceptance")
                self.assertNotIn("STEPPORT_HTTPCLIENT__BASEURL", env)
                self.assertNotIn("NOTIFICATION_URL", env)
                for key in ("APP_URL", "CUSTOMER_URL", "BANK_URL"):
                    self.assertEqual(env[key], "http://127.0.0.1:12345")
                self.assertTrue(kwargs["check"])
                calls.append(args[1:])
                if len(calls) == fail:
                    raise subprocess.CalledProcessError(1, args)
                return subprocess.CompletedProcess(args, 0)

            with self.subTest(fail=fail), patch("sys.stdout", new_callable=StringIO), \
                    patch.dict(os.environ, STEPPORT_HTTPCLIENT__BASEURL="unused", NOTIFICATION_URL="unused"), \
                    patch("run_payment.subprocess.run", side_effect=command) as process:
                if fail:
                    with self.assertRaises(subprocess.CalledProcessError):
                        run(Path("playground"), lesson=cli)
                else:
                    run(Path("playground"), lesson=cli)
                expected = [[action, *target] for action in ("check", "run") for target in targets]
                self.assertEqual(calls, expected[:fail])
                self.assertIn("down", process.call_args.args[0])

    def test_causal_overlay_uses_the_checkout_and_requires_the_negative_control(self):
        checkout = Path("playground").resolve()
        name = "TestCustomerBeforeBank"
        completed = [name, name + "/payment"]

        def command(args, *, cwd, env, **kwargs):
            self.assertEqual(cwd, checkout)
            self.assertEqual(env["GOWORK"], "off")
            self.assertIn("-race", args)
            self.assertEqual(args[-3:], ["-run", "^(TestCustomerBeforeBank|TestBankBodyFailures|TestPendingReplay)$",
                                         "./internal/payments"])
            path = next(arg.removeprefix("-overlay=") for arg in args if arg.startswith("-overlay="))
            self.assertEqual(json.loads(Path(path).read_text(encoding="utf-8")), {"Replace": {
                str(checkout / "internal/payments/stepport_customer_before_bank_test.go"):
                    str(ROOT / "acceptance/testdata/causal/customer_before_bank_test.go"),
                str(checkout / "internal/payments/stepport_bank_body_test.go"):
                    str(ROOT / "acceptance/testdata/causal/bank_body_test.go"),
                str(checkout / "internal/payments/stepport_concurrent_test.go"):
                    str(ROOT / "acceptance/testdata/causal/concurrent_test.go")
            }})
            events = [json.dumps({"Action": "pass", "Test": test}) for test in completed]
            return subprocess.CompletedProcess(args, 0, stdout="\n".join(events))

        with patch("run_payment.subprocess.run", side_effect=command):
            with self.assertRaisesRegex(RuntimeError, "negative control"):
                check_dependency_failures(checkout)
            completed.extend([name + "/detectEarlyCall", "TestBankBodyFailures", "TestBankBodyFailures/truncated"])
            with self.assertRaisesRegex(RuntimeError, "dependency check"):
                check_dependency_failures(checkout)
            completed.append("TestBankBodyFailures/stalled")
            with self.assertRaisesRegex(RuntimeError, "dependency check"):
                check_dependency_failures(checkout)
            completed.append("TestPendingReplay")
            check_dependency_failures(checkout)

    def test_does_not_reuse_the_busy_port_if_the_os_selects_it_again(self):
        with patch("run_payment.socket.socket") as allocate:
            bound = allocate.return_value.__enter__.return_value
            bound.getsockname.side_effect = [("127.0.0.1", 32772), ("127.0.0.1", 41009)]
            self.assertEqual(replacement_port(32772), "41009")
            self.assertEqual(allocate.call_count, 2)
            bound.bind.assert_called_with(("127.0.0.1", 0))

    def test_requires_every_scenario_and_replay_in_the_correct_stage(self):
        for base, notifications in ((BASE, []), (BASE[:-1], NOTIFICATIONS),
                                    (BASE + NOTIFICATIONS, []), (BASE, NOTIFICATIONS * 2),
                                    ([], [])):
            with self.subTest(base=base, notifications=notifications), self.assertRaises(RuntimeError):
                check_coverage(base, notifications)

    def test_inventory_and_summary_keep_full_payment_ids(self):
        tags = ("@P10", "@P99", "@P100", "@P1000")
        base = BASE + [f"TestPaymentInventory/base/{tag}" for tag in tags]
        runs = [f"TestPayments/{tag}" for tag in tags]
        with patch("sys.stdout", new_callable=StringIO) as output:
            actual = check_coverage(base + runs, NOTIFICATIONS)
        self.assertEqual(actual, {"base/@P01": 2, "notifications/@P14": 1,
                                  **{f"base/{tag}": 1 for tag in tags}})
        self.assertIn("6 scenarios across 7 executions", output.getvalue())
        with self.assertRaisesRegex(RuntimeError, "coverage mismatch"):
            check_coverage(base + runs[:-1] + ["TestPayments/@P100"], NOTIFICATIONS)

    def test_rejects_skips_and_failed_go_processes(self):
        output = json.dumps({"Action": "skip", "Test": "TestNotifications"})
        with self.assertRaisesRegex(RuntimeError, "TestNotifications"):
            passed_tests(subprocess.CompletedProcess(["go"], 0, stdout=output))
        with self.assertRaises(subprocess.CalledProcessError):
            passed_tests(subprocess.CompletedProcess(["go"], 1, stdout=""))

    def test_switches_to_published_notification_port_and_refreshes_playground(self):
        self.check_handoff()

    def test_retries_only_the_colliding_service_port_without_replaying_payments(self):
        for service in ("playground", "notification"):
            with self.subTest(service=service), \
                    patch("run_payment.replacement_port", return_value="41009") as replacement:
                self.check_handoff(service)
                replacement.assert_called_once_with(32772)

    def check_handoff(self, failed_service=None):
        tests = []
        projects = set()
        starts = []
        ports = []
        port_keys = ("PLAYGROUND_PORT", "NOTIFICATION_PORT", "CUSTOMER_PORT", "BANK_PORT")

        def command(args, *, env, **kwargs):
            if args[0] == "go":
                tests.append((args, env))
                names = NOTIFICATIONS if "-run" in args else BASE
                events = [json.dumps({"Action": "pass", "Test": name}) for name in names]
                return subprocess.CompletedProcess(args, 0, stdout="\n".join(events))
            project = args[args.index("-p") + 1]
            projects.add(project)
            overlay = "compose.notifications.yaml" in args
            if "up" in args:
                starts.append(overlay)
                ports.append({k: env[k] for k in port_keys})
                if failed_service and overlay and len(starts) == 2:
                    self.assertEqual(kwargs["stderr"], subprocess.PIPE)
                    return subprocess.CompletedProcess(args, 1, stderr=collision(project, failed_service))
            if "port" in args:
                published = {"playground": 3100 if overlay else 3000, "customer": 3001,
                             "bank": 3002, "notification": 3003}
                return subprocess.CompletedProcess(args, 0, stdout=f"127.0.0.1:{published[args[-2]]}\n")
            return subprocess.CompletedProcess(args, 0)

        with patch.dict(os.environ, {"NOTIFICATION_URL": "http://external",
                                     "STEPPORT_HTTPCLIENT__BASEURL": "http://external"}), \
                patch("sys.stderr", new_callable=StringIO) as diagnostics, \
                patch("run_payment.subprocess.run", side_effect=command) as process:
            with patch("builtins.print") as output:
                run(Path("playground"))
            output.assert_called_with("Verified 2 scenarios across 3 executions, including the P01 replay.")
        self.assertEqual(len(projects), 1)
        self.assertEqual(starts, [False, True, True] if failed_service else [False, True])
        self.assertEqual(ports[:2], [dict.fromkeys(port_keys, "0")] * 2)
        if failed_service:
            self.assertIn("bind: address already in use", diagnostics.getvalue())
            key = failed_service.upper() + "_PORT"
            self.assertEqual(ports[2], {**ports[1], key: "41009"})
        (base, first), (overlay, second) = tests
        self.assertIn("-json", base)
        self.assertEqual(base[base.index("-skip") + 1], "^TestNotifications$")
        self.assertNotIn("NOTIFICATION_URL", first)
        self.assertEqual(first["APP_URL"], "http://127.0.0.1:3000")
        self.assertEqual(overlay[overlay.index("-run") + 1], "^TestNotifications$")
        self.assertEqual(second["APP_URL"], "http://127.0.0.1:3100")
        self.assertEqual(second["NOTIFICATION_URL"], "http://127.0.0.1:3003")
        self.assertNotIn("STEPPORT_HTTPCLIENT__BASEURL", second)
        cleanup = process.call_args.args[0]
        self.assertIn("compose.notifications.yaml", cleanup)
        self.assertIn("down", cleanup)

    def test_propagates_failures_and_cleans_up_after_at_most_one_overlay_retry(self):
        for fail_overlay, errors in (
            (False, [collision("{project}", "playground")]),
            (True, ["container playground is unhealthy"]),
            (True, [collision("{project}", "playground") + "dependency failed to start"]),
            (True, [collision("another-project", "playground")]),
            (True, [collision("{project}", "playground"), collision("{project}", "playground", 41009)]),
        ):
            failures = []

            def command(args, **kwargs):
                if "up" in args and ("compose.notifications.yaml" in args) == fail_overlay:
                    self.assertLess(len(failures), len(errors), "unexpected Compose retry")
                    project = args[args.index("-p") + 1]
                    message = errors[len(failures)].format(project=project)
                    failures.append(message)
                    return subprocess.CompletedProcess(args, 1, stderr=message)
                if args[0] == "go":
                    return subprocess.CompletedProcess(args, 0, stdout="")
                return subprocess.CompletedProcess(args, 0, stdout="127.0.0.1:3010")

            with self.subTest(overlay=fail_overlay, errors=errors), \
                    patch("sys.stderr", new_callable=StringIO) as diagnostics, \
                    patch("run_payment.replacement_port", return_value="41009"), \
                    patch("run_payment.subprocess.run", side_effect=command) as process:
                with self.assertRaises(subprocess.CalledProcessError) as caught:
                    run(Path("playground"))
                self.assertEqual(len(failures), len(errors))
                self.assertEqual(caught.exception.stderr, failures[-1])
                self.assertIn(failures[-1], diagnostics.getvalue())
                commands = [call.args[0] for call in process.call_args_list]
                self.assertEqual(sum(args[0] == "go" for args in commands), int(fail_overlay))
                projects = {args[args.index("-p") + 1] for args in commands if args[0] == "docker"}
                self.assertEqual(len(projects), 1)
                cleanup = process.call_args.args[0]
                self.assertIn("down", cleanup)
                self.assertEqual("compose.notifications.yaml" in cleanup, fail_overlay)
