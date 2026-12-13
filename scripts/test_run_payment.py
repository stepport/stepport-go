"""Exercise the Compose handoff without starting services."""

import os
from pathlib import Path
import subprocess
import unittest
from unittest.mock import patch

from run_payment import run


class PaymentRunnerTest(unittest.TestCase):
    def test_switches_to_published_notification_port_and_refreshes_playground(self):
        tests = []
        projects = set()

        def command(args, *, env, **kwargs):
            if args[0] == "go":
                tests.append((args, env))
                return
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
            run(Path("playground"))
        self.assertEqual(len(projects), 1)
        (base, first), (overlay, second) = tests
        self.assertNotIn("-run", base)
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
                return subprocess.CompletedProcess(args, 0, stdout="127.0.0.1:3010")

            with self.subTest(overlay=fail_overlay), \
                    patch("run_payment.subprocess.run", side_effect=command) as process:
                with self.assertRaises(subprocess.CalledProcessError):
                    run(Path("playground"))
                cleanup = process.call_args.args[0]
                self.assertIn("down", cleanup)
                self.assertEqual("compose.notifications.yaml" in cleanup, fail_overlay)
