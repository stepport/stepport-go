"""Protect the attempt grammar and portable transport examples."""

import json
from pathlib import Path
import re
import unittest

from check_scenarios import classify, expression, scenarios


class ResilienceTest(unittest.TestCase):
    def test_receipt_profiles(self):
        spec = json.loads(Path("spec/http-resilience.json").read_text(encoding="utf-8"))
        catalogue = json.loads(Path("spec/steps.json").read_text(encoding="utf-8"))
        patterns = {form["id"]: expression(form["pattern"]) for form in catalogue}
        feature = Path("acceptance/features/transport.feature")
        examples = {tag["name"]: [step["text"] for step in case["steps"]]
                    for case in scenarios(feature) for tag in case["tags"]}
        self.assertEqual(len(spec["attempts"]), 5)
        self.assertEqual({c["profile"] for c in spec["attempts"]},
                         {"stall-body", "stall-headers", "stall-prefix", "truncated", "disconnect"})
        for case in spec["attempts"]:
            with self.subTest(case=case["scenario"]):
                cancel = "afterBytes" in case
                self.assertNotEqual(cancel, "timeout" in case)
                target = '"GET /test/receipt/' + case["profile"] + '"'
                mode = (f'and cancel after {case["afterBytes"]} body bytes' if cancel
                        else f'with timeout "{case["timeout"]}"')
                expected = [
                    f'I attempt an HTTP request to {target} {mode}',
                    f'the HTTP attempt should fail with "{case["failure"]}" during "{case["phase"]}"',
                    f'the HTTP attempt should finish within "{case["within"]}"',
                    'I send an HTTP request to "GET /test/receipt/fixed"',
                    'the HTTP response status should be 200',
                    'the HTTP response body should be 4 bytes',
                ]
                self.assertEqual(examples["@" + case["scenario"]], expected)
                self.assertEqual([classify(step, patterns) for step in expected[:3]],
                                 ["httpclient.cancel" if cancel else "httpclient.attempt",
                                  "httpclient.failure", "httpclient.attemptElapsed"])

        guide = Path("docs/en/http-resilience.md").read_text(encoding="utf-8")
        steps = re.findall(r"^(?:When|Then|And) (.+)$", guide, re.MULTILINE)
        self.assertTrue(steps)
        for step in steps:
            self.assertIn(step, [text for case in examples.values() for text in case])
