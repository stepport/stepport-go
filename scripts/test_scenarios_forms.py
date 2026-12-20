"""Check fixture bytes and encoded examples independently of the HTTP client."""

import hashlib
import json
from pathlib import Path
import unittest
from urllib.parse import urlencode

from check_scenarios import scenarios


ROOT = Path(__file__).resolve().parents[1]
FIXTURES = ROOT / "acceptance/fixtures"


class FormCases(unittest.TestCase):
    def setUp(self):
        self.contract = json.loads((ROOT / "spec/http-forms.json").read_text(encoding="utf-8"))

    def test_ordered_part_metadata(self):
        uploaded, captured = [], []
        for part in self.contract["multipart"]["parts"]:
            if "file" in part:
                data = bytes.fromhex(part["hex"])
                self.assertEqual(data, (FIXTURES / "uploads" / part["file"]).read_bytes())
            else:
                data = part["text"].encode("utf-8")
            common = {"name": part["name"], "size": len(data), "sha256": hashlib.sha256(data).hexdigest()}
            uploaded.append(dict(common, type=part["type"]))
            metadata = dict(common, headers={"Content-Type": [part["type"]]})
            if "file" in part:
                metadata["filename"] = part["file"]
            captured.append(metadata)
        self.assertEqual({"parts": uploaded}, json.loads((FIXTURES / "responses/attachments.json").read_text()))
        self.assertEqual(captured, json.loads((FIXTURES / "requests/parts.json").read_text()))

    def test_repeated_values(self):
        for case in self.contract["urlEncoded"]:
            fields = sorted(map(tuple, case["fields"]), key=lambda pair: pair[0])
            self.assertEqual(case["body"], urlencode(fields))
        cases = scenarios(ROOT / "acceptance/features/forms.feature")
        table, = [step["argument"]["dataTable"] for case in cases for step in case["steps"]
                  if step["text"].startswith("I send a URL-encoded form")]
        rows = [[cell["value"] for cell in row["cells"]] for row in table["rows"][1:]]
        self.assertEqual(self.contract["urlEncoded"][0]["fields"], rows)
