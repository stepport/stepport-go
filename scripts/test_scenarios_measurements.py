"""Check portable measurements independently against the public grammar."""

from base64 import b64decode
import json
from pathlib import Path
import re
import unittest

from check_scenarios import classify, expression


def measure(case, operation, args):
    """Inputs use the selected client response or attempts already in proven order."""
    if "response" in case:
        response = case["response"]
        if operation.startswith("httpclient.size"):
            return len(b64decode(response["readBase64"], validate=True))
        key = "completion" if operation == "httpclient.elapsed" else args[0]
        if key == "body read":
            return response["completion"] - response["headers"]
        return response.get(key)

    name, index, _ = args
    calls = case["attempts"]
    if name != case["mock"] or not 1 <= index <= len(calls):
        raise ValueError("expected one mock and a valid attempt index")
    current = calls[index - 1]
    if operation.startswith("httpmock.attemptSize"):
        if "bodyAsBase64" not in current:
            return None
        return len(b64decode(current["bodyAsBase64"], validate=True))

    def complete(call):
        return "fault" not in call and call.keys() >= {"status", "start", "totalTime"}

    if not complete(current):
        return None
    if operation.startswith("httpmock.service"):
        return current["totalTime"]
    if index > 1 and complete(calls[index - 2]):
        delta = current["start"] - calls[index - 2]["start"]
        if delta > 0:
            return delta
    return None


def evaluate(case, operation, args):
    observed = measure(case, operation, args)
    if observed is None:
        return "unavailable"
    bound = args[-1]
    if isinstance(bound, str):
        if not re.fullmatch(r"[0-9]+ms", bound):
            raise ValueError("measurement vectors use whole milliseconds")
        bound = int(bound[:-2])
    if operation.endswith("Minimum"):
        passed = observed >= bound
    elif operation.endswith("Maximum") or operation == "httpclient.elapsed":
        passed = observed <= bound
    else:
        passed = observed == bound
    return "pass" if passed else "fail"


class MeasurementTest(unittest.TestCase):
    def test_measurements(self):
        contract = json.loads(Path("spec/http-measurements.json").read_text(encoding="utf-8"))
        self.assertEqual(contract["unit"], "ms")
        items = json.loads(Path("spec/steps.json").read_text(encoding="utf-8"))
        forms = {step["id"]: step["pattern"] for step in items}
        grammar = {key: expression(pattern) for key, pattern in forms.items()}
        passed = set()
        for case in contract["cases"]:
            for operation, args, expected in case["checks"]:
                with self.subTest(case=case["name"], operation=operation, args=args):
                    slots = iter(args)
                    text = re.sub(r"\{(?:int|string)\}", lambda _: json.dumps(next(slots)), forms[operation])
                    self.assertEqual(list(slots), [])
                    self.assertEqual(classify(text, grammar), operation)
                    self.assertEqual(evaluate(case, operation, args), expected)
                    if expected == "pass":
                        passed.add(operation)

        guide = Path("docs/en/http-measurements.md").read_text(encoding="utf-8")
        examples = re.findall(r"^(?:Then|And) (.+)$", guide, re.MULTILINE)
        self.assertEqual({classify(text, grammar) for text in examples}, passed)
        self.assertEqual(len(passed), 12)
        features = "\n".join(p.read_text(encoding="utf-8") for p in Path("acceptance/features").glob("*.feature"))
        for example in examples:
            self.assertIn(" " + example + "\n", features)
