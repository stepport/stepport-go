"""Check portable HTTP observations against the registered step catalogue."""

import json
import re
import unittest
from itertools import combinations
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
        mock = args[1] if operation in ("header", "field") else args[0]
        calls = [event for event in traffic if event["mock"] == mock]
        if operation == "snapshot":
            return verdict(len(calls) == args[1])
        if operation in ("exact", "minimum", "maximum"):
            # These vectors use whole seconds and a monotonic read clock in ms.
            target = args[2]
            if not re.fullmatch(r"[1-9][0-9]*s", args[1]):
                raise ValueError("expected positive whole seconds")
            if operation == "minimum" and len(calls) >= target:
                return "pass"
            if operation != "minimum" and len(calls) > target:
                return "fail"
            if at >= 1000 * int(args[1][:-1]):
                return verdict(operation == "maximum" or len(calls) == target)
            continue
        if operation == "silent":
            return verdict(not traffic)
        if operation == "matched":
            return verdict(all(event["mock"] is not None for event in traffic))
        if operation == "only":
            return verdict(traffic and all(event["mock"] == args[1] for event in traffic))
        if operation.startswith("attempt"):
            return recorded_attempt(calls, operation, args)
        if operation == "before":
            if any(case.get("mockProviders", {}).get(name, case["provider"]) != case["provider"] for name in args):
                return "unavailable"
            other = [event for event in traffic if event["mock"] == args[1]]
            return route_order(calls, other)
        if operation in ("fixture", "header", "field"):
            # Fixture comparisons and selectors are separate portable contracts.
            # Here we check cardinality using their results as input.
            if any("matches" not in call for call in calls):
                return "unavailable"
            fixture = args[1] if operation == "fixture" else args[2]
            matched = [call for call in calls if fixture in call["matches"]]
            if operation == "fixture":
                return verdict(calls and len(matched) == len(calls))
            if len(matched) != 1:
                return "fail"
            if operation == "header":
                if "headers" not in matched[0]:
                    return "unavailable"
                values = header_values(matched[0], args[0])
            else:
                values = matched[0]["fields"].get(args[0], [])
            return verdict(len(values) == 1)
        if operation in ("every", "absent"):
            if not calls:
                return "fail"
            if any("headers" not in event for event in calls):
                return "unavailable"
            for event in calls:
                values = header_values(event, args[1])
                if values != args[2:]:
                    return "fail"
            return "pass"
        raise ValueError(operation)
    return "unavailable"


def header_values(event, header):
    return [value for name, items in event["headers"].items()
            if name.lower() == header.lower() for value in items]


def verdict(condition):
    return "pass" if condition else "fail"


def route_order(left, right):
    """Every call on the first route must end before any on the second starts."""
    if not left or not right:
        return "fail"
    if any("interval" not in call for call in left + right):
        return "unavailable"
    if max(call["interval"][1] for call in left) < min(call["interval"][0] for call in right):
        return "pass"
    if min(call["interval"][1] for call in right) < max(call["interval"][0] for call in left):
        return "fail"
    return "ambiguous"


def recorded_attempt(calls, operation, args):
    index = args[1]
    if not 1 <= index <= len(calls):
        return "fail"
    if len(calls) > 1:
        # A verified transition is [one-based position, total states]. Only
        # one occurrence of every state proves the full matching order.
        chain = sorted(call.get("transition", []) for call in calls)
        if chain == [[i + 1, len(calls)] for i in range(len(calls))]:
            calls = sorted(calls, key=lambda call: call["transition"])
            timed = [call["interval"] for call in calls if "interval" in call]
            if any(right[1] < left[0] for left, right in combinations(timed, 2)):
                return "ambiguous"
        else:
            if any("interval" not in call for call in calls):
                return "unavailable"
            calls = sorted(calls, key=lambda call: call["interval"][0])
            if any(a["interval"][1] >= b["interval"][0] for a, b in zip(calls, calls[1:])):
                return "ambiguous"

    call = calls[index - 1]
    if operation == "attemptRequest":
        return "unavailable" if "matches" not in call else verdict(args[2] in call["matches"])
    reply = call.get("reply")
    if not reply:
        return "unavailable"
    if operation == "attemptFault":
        return verdict(reply.get("fault") == args[2])
    if "fault" in reply or "status" not in reply or "interval" not in call:
        return "unavailable"
    if operation == "attempt":
        return verdict(reply["status"] == args[2])
    if operation == "attemptHeader":
        return "unavailable" if "headers" not in reply else verdict(header_values(reply, args[2]) == [args[3]])
    if operation == "attemptBody":
        if reply.get("truncated") or "matches" not in reply:
            return "unavailable"
        return verdict(args[2] in reply["matches"])
    raise ValueError(operation)


class ObservationTest(unittest.TestCase):
    def setUp(self):
        self.contract = json.loads(Path("spec/http-observations.json").read_text(encoding="utf-8"))
        steps = json.loads(Path("spec/steps.json").read_text(encoding="utf-8"))
        self.patterns = {form["id"]: form["pattern"] for form in steps}
        self.current = {key: expression(pattern) for key, pattern in self.patterns.items()}
        self.operations = self.contract["steps"]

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
                    key = self.operations[operation]
                    pattern = self.patterns[key]
                    text = re.sub(r"\{(?:int|string)\}", lambda _: json.dumps(next(slots)), pattern)
                    self.assertEqual(list(slots), [])
                    self.assertEqual(classify(text, self.current), key)
                    self.assertEqual(evaluate(case, self.contract["events"], operation, args), expected)
                    outcomes.add(expected)
                    if expected == "pass":
                        passed.add(operation)
        self.assertEqual(passed, self.operations.keys() - {"observe"})
        self.assertEqual(outcomes, {"pass", "fail", "ambiguous", "unavailable", "cancelled"})
        self.assertEqual({name.split()[0] for name in names}, {"P04", "P05", "P10", "P11", "P14", "P15", "P29", "P32"})

    def test_documented_grammar(self):
        page = Path("docs/en/http-observations.md").read_text(encoding="utf-8")
        examples = re.findall(r"^(?:Given|Then|And) (.+)$", page, re.MULTILINE)
        self.assertEqual({classify(text, self.current) for text in examples}, set(self.operations.values()))
        for text in examples:
            self.assertEqual(classify(text, self.current | {"custom": expression(text)}), "ambiguous")
        for case in json.loads(Path("spec/step-cases.json").read_text(encoding="utf-8")):
            extra = {"custom": expression(case["custom"])} if "custom" in case else {}
            self.assertEqual(classify(case["text"], self.current | extra), case["expected"])
