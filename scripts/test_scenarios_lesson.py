"""The short lesson must use actual passing steps, including full arguments."""

import json
from pathlib import Path
import re
import unittest

from check_scenarios import classify, expression, scenarios


ROOT = Path(__file__).resolve().parents[1]


def steps_for(file, tag):
    rows = [s for s in scenarios(ROOT / "acceptance/features" / file)
            if tag in [t["name"] for t in s["tags"]]]
    scenario, = rows
    if "@expected-failure" in {t["name"] for t in scenario["tags"]}:
        raise ValueError(f"{tag} must be a passing scenario")
    return scenario["steps"]


class LessonTest(unittest.TestCase):
    def test_examples_match_the_reference_scenarios(self):
        health = ROOT / "examples/http/features/health.feature"
        retry = ROOT / "examples/payments/retry.feature"
        create = steps_for("authorization.feature", "@P01")
        read = steps_for("lifecycle.feature", "@P16")
        full = iter(steps_for("resilience.feature", "@P10"))
        short, = scenarios(retry)
        self.assertEqual(len(short["steps"]), 13)
        for step in short["steps"]:
            self.assertTrue(any(ref["text"] == step["text"] and ref.get("argument") == step.get("argument")
                                for ref in full), step["text"])
        forms = json.loads((ROOT / "spec/steps.json").read_text(encoding="utf-8"))
        patterns = {f["id"]: expression(f["pattern"]) for f in forms}
        basic = {classify(s["text"], patterns) for s in create + read}
        self.assertEqual(len(basic), 9)
        self.assertEqual({classify(s["text"], patterns) for s in short["steps"]} - basic,
                         {"httpclient.headers", "httpmock.count", "httpmock.everyRequest", "httpmock.attemptStatus"})
        for lang in ("en", "pt-BR"):
            guide = (ROOT / "docs" / lang / "learn-http.md").read_text(encoding="utf-8")
            first, pay, get, last = re.findall(r"```gherkin\n(.*?)\n```", guide, re.S)
            self.assertEqual(first, health.read_text(encoding="utf-8").strip())
            self.assertEqual(last, retry.read_text(encoding="utf-8").strip())
            for excerpt, steps, count in ((pay, create, 7), (get, read, 4)):
                self.assertEqual([line.split(" ", 1)[1] for line in excerpt.splitlines()],
                                 [s["text"] for s in steps[-count:]])
