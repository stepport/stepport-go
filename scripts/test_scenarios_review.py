"""Check the HTTP review harness without running Go, Docker or network services."""

from collections import Counter
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import review_http as review
import run_payment as payment


class ReviewTest(unittest.TestCase):
    def test_only_p01_gets_the_original_p27_override(self):
        features = payment.ROOT / "acceptance/features"
        original = (features / "authorization.feature").read_text(encoding="utf-8")
        diagnostic = (features / "diagnostics.feature").read_text(encoding="utf-8")
        p27 = diagnostic.split("@P27")[1]
        override = p27[p27.index("    And I set"):p27.index("    When I send")]
        self.assertIn("Bearer ${env.INVALID_TOKEN}", override)
        broken = review.broken_feature(features)
        self.assertIn(override + "    When I send", broken.split("@P01")[1].split("@P02")[0])
        self.assertEqual(broken.replace(override, "", 1), original)

    def test_inventory_needs_every_http_case_and_only_p01_twice(self):
        cases = Counter(f"base/@P{i:02d}" for i in range(1, 78) if i not in (14, 15, 30, 31, 39, 42))
        cases.update(["notifications/@P14", "notifications/@P15", "notifications/@P39", "notifications/@P42"])
        complete = cases + Counter(["base/@P01"])
        review.check_inventory(complete)
        for wrong in (cases, cases + Counter(["base/@P02"]), complete - Counter(["notifications/@P14"])):
            with self.assertRaisesRegex(RuntimeError, "P01 replay"):
                review.check_inventory(wrong)

    @patch("review_http.subprocess.run")
    def test_controls_reject_empty_missing_repeated_or_skipped_cases(self, run):
        def event(test, action="pass"):
            return json.dumps({"Action": action, "Test": test})

        first, second = "TestAuthorControls", "TestAuthorControlDuplicate"
        events = [event(first), event(second)] + [event(f"{first}/{i}") for i in range(11)]
        events += [event(f"{second}/{i}") for i in range(3)]
        run.return_value = subprocess.CompletedProcess([], 0, stdout="\n".join(events))
        review.check_controls(Path("archive"), {})
        for wrong in ([], events[1:], events[:-1], events[:-1] + [events[-2]], events + [event(first, "skip")]):
            run.return_value = subprocess.CompletedProcess([], 0, stdout="\n".join(wrong))
            with self.assertRaises(RuntimeError):
                review.check_controls(Path("archive"), {})

    @patch.dict(os.environ, STEPPORT_HTTPCLIENT__BASEURL="shared", NOTIFICATION_URL="shared",
                APP_URL="shared", PLAYGROUND_TOKEN="shared", GOWORK="shared")
    @patch("run_payment.subprocess.run")
    def test_exercise_gets_private_environment_and_cleans_up_on_error(self, run):
        run.return_value = subprocess.CompletedProcess([], 0, stdout="127.0.0.1:12345\n")

        def exercise(env):
            self.assertEqual(env["GOWORK"], "off")
            self.assertNotIn("STEPPORT_HTTPCLIENT__BASEURL", env)
            self.assertNotIn("NOTIFICATION_URL", env)
            self.assertNotEqual(env["PLAYGROUND_TOKEN"], "shared")
            for name in ("APP_URL", "CUSTOMER_URL", "BANK_URL"):
                self.assertEqual(env[name], "http://127.0.0.1:12345")
            raise RuntimeError("failed trial")

        with self.assertRaisesRegex(RuntimeError, "failed trial"):
            payment.run(Path("playground"), exercise=exercise)
        commands = [call.args[0] for call in run.call_args_list]
        self.assertEqual([args[6] for args in commands], ["up", "port", "port", "port", "down"])
        self.assertEqual(commands[0][:6], commands[-1][:6])
        self.assertIn("--volumes", commands[-1])

    @patch("run_payment.check_coverage")
    @patch("run_payment.subprocess.run")
    def test_both_inventory_stages_execute_in_the_archive(self, run, coverage):
        archive = Path("archive")

        def command(args, *, cwd, **kwargs):
            if args[0] == "docker":
                return subprocess.CompletedProcess(args, 0, stdout="127.0.0.1:12345")
            self.assertEqual(cwd, archive)
            name = "TestNotifications" if "-run" in args else "TestAuthorization"
            return subprocess.CompletedProcess(args, 0, stdout=json.dumps({"Action": "pass", "Test": name}))

        run.side_effect = command
        self.assertIs(payment.run(Path("playground"), root=archive), coverage.return_value)
        coverage.assert_called_once_with(["TestAuthorization"], ["TestNotifications"])

    @patch("review_http.HTTPServer")
    @patch("review_http.subprocess.run")
    def test_repair_rejects_redirected_service_and_token_in_cli_output(self, run, server):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            with self.assertRaisesRegex(RuntimeError, "loopback"):
                review.repair_trial(root, "cli", {"APP_URL": "http://shared.invalid:80"}, False)
            server.assert_not_called()
            (root / "acceptance").mkdir()
            run.return_value = subprocess.CompletedProcess([], 1, stdout="", stderr="synthetic-token")
            env = {"APP_URL": "http://127.0.0.1:8080", "PLAYGROUND_TOKEN": "synthetic-token"}
            with patch("review_http.broken_feature", return_value=""), self.assertRaisesRegex(RuntimeError, "credential"):
                review.repair_trial(root, "cli", env, True)
            server.return_value.__enter__.return_value.shutdown.assert_called_once()
