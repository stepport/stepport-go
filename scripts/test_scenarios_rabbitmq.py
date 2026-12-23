"""Compare the RabbitMQ grammar with the same optional selections used by Go."""

from itertools import combinations
import json
from pathlib import Path
import unittest

from check_scenarios import check_argument, classify, expression, extension_forms, load_extensions


class RabbitMQGrammarTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        root = Path(__file__).resolve().parents[1]
        builtins = json.loads((root / "spec/steps.json").read_text(encoding="utf-8"))
        cls.http = {f["id"]: expression(f["pattern"]) for f in builtins}
        cls.contracts = {spec["step"]["id"].partition(".")[0]: spec for _, spec in load_extensions(root)}
        cls.forms = extension_forms(cls.contracts["rabbitmq"], "rabbitmq")

    def test_cases_require_explicit_selection_even_with_storage(self):
        providers = {
            owner: {f["id"]: expression(f["pattern"]) for f in extension_forms(self.contracts[owner], owner)}
            for owner in ("postgresql", "rabbitmq", "redis")
        }
        for count in range(len(providers) + 1):
            for selected in combinations(providers, count):
                with self.subTest(selected=selected):
                    patterns = self.http.copy()
                    for owner in selected:
                        patterns.update(providers[owner])
                    for case in self.contracts["rabbitmq"]["stepCases"]:
                        expected = case["expected"] if "rabbitmq" in selected else "undefined"
                        self.assertEqual(classify(case["text"], patterns), expected, case["text"])

    def test_examples_are_slot_only_and_can_conflict_with_custom_steps(self):
        self.assertEqual([f["id"] for f in self.forms], [
            "rabbitmq.observe", "rabbitmq.match", "rabbitmq.count", "rabbitmq.capture", "rabbitmq.send",
        ])
        patterns = {f["id"]: expression(f["pattern"]) for f in self.forms}
        for form in self.forms:
            with self.subTest(step=form["id"]):
                for argument in ("dataTable", "docString"):
                    with self.assertRaisesRegex(ValueError, "unexpected argument"):
                        check_argument(form, {argument: {}})
                # Even an exact custom pattern must not shadow a more general form.
                text = form["example"]
                selected = self.http | patterns | {"custom": expression(text)}
                self.assertEqual(classify(text, selected), "ambiguous")
