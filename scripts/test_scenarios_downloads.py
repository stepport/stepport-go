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

    def test_receipt_digests(self):
        # Compute each decoded expectation directly from its byte offsets.
        receipt = bytes(range(256)) * 8192
        spans = {"@P55": [receipt], "@P56": [receipt[:1048575], receipt[1048575:]],
                 "@P57": [receipt], "@P58": [receipt], "@P59": [receipt[:32]]}
        feature = Path("acceptance/features/downloads.feature")
        examples = []
        for case in scenarios(feature):
            tag = next(tag["name"] for tag in case["tags"] if tag["name"].startswith("@P"))
            with self.subTest(tag=tag):
                steps = [step["text"] for step in case["steps"]]
                examples.extend(steps)
                digests = [step.split('"')[-2] for step in steps if '"decoded" SHA-256' in step]
                self.assertEqual(digests, [hashlib.sha256(part).hexdigest() for part in spans.pop(tag)])
        self.assertEqual(spans, {})
        guide = Path("docs/en/http-downloads.md").read_text(encoding="utf-8")
        for step in re.findall(r"^(?:Given|When|Then|And) (.+)$", guide, re.MULTILINE):
            self.assertIn(step, examples)
