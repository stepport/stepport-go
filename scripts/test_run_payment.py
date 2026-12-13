"""Exercise the Compose handoff without starting services."""

import json
import os
from pathlib import Path
import subprocess
import unittest
from unittest.mock import patch

from run_payment import check_coverage, passed_tests, run


BASE = ["TestPaymentInventory/base/@P01", "TestPaymentInventory/notifications/@P14",
        "TestAuthorization/@P01", "TestAuthorization/@P01#01"]
NOTIFICATIONS = ["TestNotifications/@P14"]


class PaymentRunnerTest(unittest.TestCase):
    def test_requires_every_scenario_and_replay_in_the_correct_stage(self):
        for base, notifications in ((BASE, []), (BASE[:-1], NOTIFICATIONS),
                                    (BASE + NOTIFICATIONS, []), (BASE, NOTIFICATIONS * 2),
                                    ([], [])):
            with self.subTest(base=base, notifications=notifications), self.assertRaises(RuntimeError):
                check_coverage(base, notifications)

    def test_rejects_skips_and_failed_go_processes(self):
        output = json.dumps({"Action": "skip", "Test": "TestNotifications"})
        with self.assertRaisesRegex(RuntimeError, "TestNotifications"):
            passed_tests(subprocess.CompletedProcess(["go"], 0, stdout=output))
        with self.assertRaises(subprocess.CalledProcessError):
            passed_tests(subprocess.CompletedProcess(["go"], 1, stdout=""))

    def test_switches_to_published_notification_port_and_refreshes_playground(self):
        tests = []
        projects = set()

        def command(args, *, env, **kwargs):
            if args[0] == "go":
                tests.append((args, env))
                names = NOTIFICATIONS if "-run" in args else BASE
                events = [json.dumps({"Action": "pass", "Test": name}) for name in names]
                return subprocess.CompletedProcess(args, 0, stdout="\n".join(events))
            projects.add(args[args.index("-p") + 1])
            overlay = "compose.notifications.yaml" in args
            if "port" in args:
                ports = {"playground": 3100 if overlay else 3000, "customer": 3001,
                         "bank": 3002, "notification": 3003}
                return subprocess.CompletedProcess(args, 0, stdout=f"127.0.0.1:{ports[args[-2]]}\n")
            return subprocess.CompletedProcess(args, 0)

        with patch.dict(os.environ, {"NOTIFICATION_URL": "http://external",
                                     "STEPPORT_HTTPCLIENT__BASEURL": "http://external"}), \
                patch("run_payment.subprocess.run", side_effect=command) as process:
            with patch("builtins.print") as output:
                run(Path("playground"))
            output.assert_called_once_with("Verified 2 scenarios across 3 executions, including the P01 replay.")
        self.assertEqual(len(projects), 1)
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

    def test_cleans_up_after_either_stack_fails(self):
        for fail_overlay in (False, True):
            def command(args, **kwargs):
                if "up" in args and ("compose.notifications.yaml" in args) == fail_overlay:
                    raise subprocess.CalledProcessError(1, args)
                if args[0] == "go":
                    return subprocess.CompletedProcess(args, 0, stdout="")
                return subprocess.CompletedProcess(args, 0, stdout="127.0.0.1:3010")

            with self.subTest(overlay=fail_overlay), \
                    patch("run_payment.subprocess.run", side_effect=command) as process:
                with self.assertRaises(subprocess.CalledProcessError):
                    run(Path("playground"))
                cleanup = process.call_args.args[0]
                self.assertIn("down", cleanup)
                self.assertEqual("compose.notifications.yaml" in cleanup, fail_overlay)
