"""Check the portable download measurements independently of the Go reader."""

import base64
import gzip
import hashlib
import io
import json
from pathlib import Path
import re
import unittest

from check_scenarios import scenarios


def measurements(data):
    return {"size": len(data), "sha256": hashlib.sha256(data).hexdigest()}


def evaluate(case):
    data = base64.b64decode(case["readBase64"], validate=True)
    limit = case["decodedLimit"]
    encoded = None
    if case.get("uncompressed"):
        if "encodedLimit" in case:
            return {"error": "unavailable"}
    else:
        if len(data) > case.get("encodedLimit", 64 << 20):
            return {"error": "encoded"}
        encoded = measurements(data)
        coding = case.get("coding", "identity")
        if coding == "gzip":
            try:
                with gzip.GzipFile(fileobj=io.BytesIO(data)) as member:
                    data = member.read(limit + 1)
            except (gzip.BadGzipFile, EOFError):
                return {"error": "gzip"}
        elif coding != "identity":
            return {"error": "coding"}
    if len(data) > limit:
        return {"error": "decoded"}
    result = {"decoded": measurements(data)}
    if encoded is not None:
        result["encoded"] = encoded
    return result


class DownloadTest(unittest.TestCase):
    def test_download_cases(self):
        spec = json.loads(Path("spec/http-downloads.json").read_text(encoding="utf-8"))
        for case in spec["cases"]:
            with self.subTest(case=case["name"]):
                expected = {k: v for k, v in case.items() if k in {"encoded", "decoded", "error"}}
                self.assertEqual(evaluate(case), expected)

    def test_header_capture_requires_one_value(self):
        spec = json.loads(Path("spec/http-downloads.json").read_text(encoding="utf-8"))
        for case in spec["headerCaptures"]:
            with self.subTest(case=case["name"]):
                values = case["values"]
                outcome = {"capture": values[0]} if len(values) == 1 else {"error": "selection"}
                self.assertEqual({k: v for k, v in case.items() if k in {"capture", "error"}}, outcome)

    def test_receipt_digests(self):
        # Compute each decoded expectation directly from its byte offsets.
        receipt = bytes(range(256)) * 8192
        spans = {"@P55": [receipt], "@P56": [receipt[:1048575], receipt[1048575:]],
                 "@P57": [receipt], "@P58": [receipt], "@P59": [receipt[:32]]}
        feature = Path("acceptance/features/downloads.feature")
        for case in scenarios(feature):
            tag = next(tag["name"] for tag in case["tags"] if tag["name"].startswith("@P"))
            with self.subTest(tag=tag):
                steps = [step["text"] for step in case["steps"]]
                capture = 'I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"'
                references = [step for step in steps if '${receiptDigest}' in step]
                if tag in {"@P55", "@P56", "@P57"}:
                    self.assertEqual(steps.count(capture), 1)
                    self.assertEqual(len(references), 1)
                    self.assertLess(steps.index(capture), steps.index(references[0]))
                    subject = 'header "X-Receipt-SHA256"' if tag == "@P56" else '"decoded" SHA-256'
                    self.assertIn(subject, references[0])
                digests = [step.split('"')[-2] for step in steps if '"decoded" SHA-256' in step and step not in references]
                self.assertEqual(digests, [hashlib.sha256(part).hexdigest() for part in spans.pop(tag)])
        self.assertEqual(spans, {})

    def test_guide_excerpts(self):
        # Match complete sequences, including Background steps in P16.
        examples = {}
        for feature in ("downloads", "lifecycle", "mocks", "semantics"):
            for case in scenarios(Path(f"acceptance/features/{feature}.feature")):
                for tag in case["tags"]:
                    examples[tag["name"]] = "\n".join(step["text"] for step in case["steps"])
        for name, tags in (("downloads", {"@P56", "@P57", "@P58"}),
                           ("captures", {"@P16", "@P29", "@P55", "@P63"})):
            guide = Path(f"docs/en/http-{name}.md").read_text(encoding="utf-8")
            covered = set()
            for block in re.findall(r"```gherkin\n(.*?)```", guide, re.DOTALL):
                steps = re.findall(r"^(?:Given|When|Then|And) (.+)$", block, re.MULTILINE)
                self.assertTrue(steps)
                matches = {tag for tag in tags if "\n".join(steps) in examples[tag]}
                self.assertTrue(matches, block)
                covered.update(matches)
            self.assertEqual(covered, tags)
