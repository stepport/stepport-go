"""Offline examples for the proposed HTTP observations. No provider or step registration."""

import json
import re
import unittest
from pathlib import Path

from check_scenarios import classify, expression


def evaluate(case, events, operation, args):
    """Read complete snapshots of one dedicated provider, in observation order."""
    before = set(case.get("before", []))
    previous = before
    for at, ids in case["reads"]:
        if ids == "cancelled":
            return "cancelled"
        if not isinstance(ids, list) or len(ids) != len(set(ids)) or not previous.issubset(ids):
            return "unavailable"
        previous = set(ids)
        traffic = [events[key] for key in ids if key not in before]
        calls = [event for event in traffic if event["mock"] == args[0]]
        if operation == "exact":
            # These vectors use whole seconds and a monotonic read clock in ms.
            target = args[2]
            if len(calls) > target:
                return "fail"
            if not re.fullmatch(r"[1-9][0-9]*s", args[1]):
                raise ValueError("expected positive whole seconds")
            if at >= 1000 * int(args[1][:-1]):
                return verdict(len(calls) == target)
            continue
        if operation == "silent":
            return verdict(not traffic)
        if operation == "matched":
            return verdict(all(event["mock"] is not None for event in traffic))
        if operation == "only":
            return verdict(traffic and all(event["mock"] == args[1] for event in traffic))
        if operation == "attempt":
            return recorded_status(calls, args[1], args[2])
        if operation in ("every", "absent"):
            if not calls:
                return "fail"
            if any("headers" not in event for event in calls):
                return "unavailable"
            for event in calls:
                values = [value for name, items in event["headers"].items()
                          if name.lower() == args[1].lower() for value in items]
                if values != args[2:]:
                    return "fail"
            return "pass"
        raise ValueError(operation)
    return "unavailable"


def verdict(condition):
    return "pass" if condition else "fail"


def recorded_status(calls, index, expected):
    if not 1 <= index <= len(calls):
        return "fail"
    if len(calls) > 1:
        if any("interval" not in call for call in calls):
            return "unavailable"
        calls = sorted(calls, key=lambda call: call["interval"][0])
        for left, right in zip(calls, calls[1:]):
            if left["interval"][1] >= right["interval"][0]:
                return "ambiguous"
    status = calls[index - 1].get("recorded")
    return "unavailable" if status is None else verdict(status == expected)


class ObservationTest(unittest.TestCase):
    def setUp(self):
        self.contract = json.loads(Path("spec/http-observations.json").read_text(encoding="utf-8"))
        self.draft = {name: expression(pattern) for name, pattern in self.contract["proposals"].items()}

    def test_payment_observations(self):
        names, passed, outcomes = set(), set(), set()
        for case in self.contract["cases"]:
            self.assertNotIn(case["name"], names)
            names.add(case["name"])
            for operation, args, expected in case["checks"]:
                with self.subTest(case=case["name"], operation=operation, args=args):
                    if operation in ("silent", "matched", "only"):
                        self.assertEqual(args[0], case["provider"])
                    slots = iter(args)
                    pattern = self.contract["proposals"][operation]
                    text = re.sub(r"\{(?:int|string)\}", lambda _: json.dumps(next(slots)), pattern)
                    self.assertEqual(list(slots), [])
                    self.assertEqual(classify(text, self.draft), operation)
                    self.assertEqual(evaluate(case, self.contract["events"], operation, args), expected)
                    outcomes.add(expected)
                    if expected == "pass":
                        passed.add(operation)
        self.assertEqual(passed, self.draft.keys() - {"observe"})
        self.assertEqual(outcomes, {"pass", "fail", "ambiguous", "unavailable", "cancelled"})
        self.assertEqual({name.split()[0] for name in names}, {"P04", "P10", "P11", "P14", "P15"})

    def test_draft_grammar_is_separate(self):
        steps = json.loads(Path("spec/steps.json").read_text(encoding="utf-8"))
        current = {form["id"]: expression(form["pattern"]) for form in steps}
        self.assertFalse(current.keys() & self.draft.keys())
        combined = current | self.draft
        page = Path("docs/en/http-observations.md").read_text(encoding="utf-8")
        examples = re.findall(r"^(?:Given|Then|And) (.+)$", page, re.MULTILINE)
        self.assertEqual({classify(text, combined) for text in examples}, self.draft.keys())
        for text in examples:
            self.assertEqual(classify(text, current), "undefined")
            self.assertEqual(classify(text, combined | {"custom": expression(text)}), "ambiguous")
        for case in json.loads(Path("spec/step-cases.json").read_text(encoding="utf-8")):
            extra = {"custom": expression(case["custom"])} if "custom" in case else {}
            self.assertEqual(classify(case["text"], combined | extra), case["expected"])
