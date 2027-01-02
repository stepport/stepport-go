"""Validate the inventory runner's evidence without a subprocess or AWS."""

import json
from subprocess import CompletedProcess
import unittest

from run_inventory import CASES, check_overlap, verify


def result(*events, code=0):
    return CompletedProcess([], code, "\n".join(json.dumps(e) for e in events), "private-stderr")


def passing():
    yield {"Action": "run", "Test": "TestInventory", "Time": "2026-01-01T00:00:00Z"}
    for name in CASES:
        yield {"Action": "pass", "Test": "TestInventory/" + name, "Elapsed": 0.01}
    yield {"Action": "pass", "Test": "TestInventory", "Time": "2026-01-01T00:00:01Z", "Elapsed": 1}
    yield {"Action": "pass"}


class InventoryTests(unittest.TestCase):
    def test_requires_complete_unique_cases(self):
        events = list(passing())
        self.assertEqual(len(verify(result(*events))[2]), 14)
        for invalid in (result(*events, code=1), result(*events[1:]), result(*events[:-1]),
                        result(*events, events[1]), result(events[0], *events[2:]),
                        result(events[0], *events), result(*events[:-1], events[1], events[-1]),
                        result(dict(events[0], Action="unexpected"), *events),
                        result(dict(events[1], Test="private-case"), *events)):
            with self.assertRaises(RuntimeError) as raised:
                verify(invalid)
            self.assertNotIn("private", str(raised.exception))

    def test_controls_cannot_skip_or_expose_diagnostics(self):
        for action in ("skip", "fail"):
            for name in ("TestInventory/cancel", "private-name"):
                event = {"Action": action, "Test": name, "Output": "private-output"}
                with self.assertRaises(RuntimeError) as raised:
                    verify(result(event, *passing()))
                self.assertNotIn("private", str(raised.exception))

    def test_missing_or_invalid_times(self):
        events = list(passing())
        for invalid in (dict(events[1], Elapsed=-1), dict(events[1], Elapsed="private"),
                        dict(events[1], Elapsed=float("nan")), {"private": 1}):
            with self.assertRaises(RuntimeError) as raised:
                verify(result(events[0], invalid, *events[2:]))
            self.assertNotIn("private", str(raised.exception))

    def test_overlap_must_be_positive(self):
        check_overlap([(1, 3, {}), (2, 4, {})])
        for start in (3, 4):
            with self.assertRaisesRegex(RuntimeError, "did not overlap"):
                check_overlap([(1, 3, {}), (start, 5, {})])
