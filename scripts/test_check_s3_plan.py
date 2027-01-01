"""Keep the manual AWS review offline, bounded and free of sensitive output."""

from contextlib import redirect_stderr, redirect_stdout
from io import StringIO
import os
import unittest
from unittest.mock import patch

import check_s3_plan as plan


class S3PlanTest(unittest.TestCase):
    def command(self, args, status):
        output = StringIO()
        with redirect_stdout(output), redirect_stderr(output), patch("socket.socket") as network:
            self.assertEqual(plan.main(args), status)
            network.assert_not_called()
        self.assertNotIn("private", output.getvalue())
        return output.getvalue()

    def test_disabled_and_unsupported_settings(self):
        with patch.dict(os.environ, AWS_PROFILE="private", AWS_ENDPOINT_URL="private"), patch.object(
            plan, "rehearse"
        ) as simulate:
            self.assertIn("Disabled", self.command([], 0))
            for args in (["--live"], ["--rehearse", "--bucket", "private"], ["--rehearse"] * 2):
                self.command(args, 2)
            simulate.assert_not_called()

    def test_budget_and_redaction(self):
        output = self.command(["--rehearse"], 0)
        self.assertIn("5 STS, 5 PUT, 18 GET, 4 DELETE", output)
        self.assertIn("4194304 bytes", output)
        self.assertIn("pending", output)
        with patch.object(plan, "rehearse", side_effect=ValueError("private")):
            self.command(["--rehearse"], 1)

    def test_independent_reserve_and_deadline(self):
        now = 0
        active = plan.Budget(clock=lambda: now)
        for _ in range(5):
            active.reserve("PUT")
        for op in ("PUT", "DELETE", "LIST"):
            with self.assertRaises(ValueError):
                active.reserve(op)
        now = 60
        with self.assertRaises(ValueError):
            active.reserve("GET")
        cleanup = plan.Budget(cleanup=True, clock=lambda: now)
        with self.assertRaises(ValueError):
            cleanup.reserve("PUT")
        cleanup.reserve("GET")
        now = 90
        objects = {plan.PROBE: b"owned", plan.SENTINEL: b"foreign"}
        with self.assertRaises(ValueError):
            plan.cleanup(objects, {plan.PROBE: b"owned"}, cleanup)
        self.assertIn(plan.PROBE, objects)

    def test_request_and_response_caps(self):
        active = plan.Budget()
        active.reserve("PUT", request_bytes=65536, response_bytes=65536)
        for field in ("request_bytes", "response_bytes"):
            for size in (-1, 65537):
                with self.subTest(field=field, size=size), self.assertRaises(ValueError):
                    active.reserve("PUT", **{field: size})
        self.assertEqual(active.remaining["PUT"], 4)
        objects = {plan.PROBE: b"x" * 65537, plan.SENTINEL: b"foreign"}
        with self.assertRaises(ValueError):
            plan.cleanup(objects, {plan.PROBE: objects[plan.PROBE]}, plan.Budget(cleanup=True))
        self.assertIn(plan.PROBE, objects)

    def test_cancel_after_probe_creation(self):
        reserve = plan.Budget.reserve
        attempts = []

        def interrupt(budget, operation, **sizes):
            attempts.append(operation)
            if operation == "PUT" and attempts.count("PUT") == 2:
                raise KeyboardInterrupt
            reserve(budget, operation, **sizes)

        with patch.object(plan.Budget, "reserve", interrupt), self.assertRaises(KeyboardInterrupt):
            plan.rehearse()
        # Verify, delete and confirm the probe, then verify the sentinel.
        self.assertEqual(attempts[-4:], ["GET", "DELETE", "GET", "GET"])

    def test_partial_setup_and_unconfirmed_write(self):
        pending = plan.REPORTS[0]
        objects = {plan.SENTINEL: b"foreign", plan.PROBE: b"owned", pending: b"unknown"}
        cleanup = plan.Budget(cleanup=True)
        plan.cleanup(objects, {plan.PROBE: b"owned"}, cleanup)
        self.assertEqual(objects, {plan.SENTINEL: b"foreign", pending: b"unknown"})
        self.assertEqual(cleanup.remaining, {"GET": 6, "DELETE": 3})

    def test_foreign_key_changed_or_missing_object(self):
        for key in (plan.SENTINEL, plan.PREFIX + "other", plan.PROBE, plan.REPORTS[0]):
            objects = {plan.SENTINEL: b"foreign", plan.PREFIX + "other": b"foreign", plan.PROBE: b"changed"}
            before = objects.copy()
            with self.subTest(key=key), self.assertRaises(ValueError):
                plan.cleanup(objects, {key: b"foreign"}, plan.Budget(cleanup=True))
            self.assertEqual(objects, before)

    def test_damaged_sentinel(self):
        with self.assertRaisesRegex(ValueError, "sentinel"):
            plan.cleanup({plan.SENTINEL: b"changed"}, {}, plan.Budget(cleanup=True))
