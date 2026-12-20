"""Cross-check the portable HTTP metadata examples with independent readers."""

from email.message import Message
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

from run_payment import ROOT, check_contract_fixtures


class ResponseContractTests(unittest.TestCase):
    def test_repeated_fields(self):
        cases = json.loads((ROOT / "spec/http-metadata.json").read_text(encoding="utf-8"))
        for case in cases["headers"]:
            headers = Message()
            for value in case["values"]:
                headers["X-Test"] = value
            values = headers.get_all("x-test", [])
            self.assertEqual(case["count"], len(values))
            self.assertEqual(case["capture"], values[0] if len(values) == 1 else None)

    def test_contract_fixture_drift(self):
        with TemporaryDirectory() as root:
            directory = Path(root, "contracts")
            directory.mkdir()
            for name in ("payments.json", "examples.json"):
                src = ROOT / "acceptance/fixtures/contracts" / name
                (directory / name).write_text(src.read_text(encoding="utf-8"), encoding="utf-8")
            check_contract_fixtures(root)
            (directory / "payments.json").write_text("{}", encoding="utf-8")
            with self.assertRaisesRegex(RuntimeError, "payments.json"):
                check_contract_fixtures(root)

    def test_independent_response_examples(self):
        examples = ROOT / "acceptance/fixtures/contracts/examples.json"
        for case in json.loads(examples.read_text(encoding="utf-8")):
            data = case["body"]
            if case["status"] == 404:
                expected = data == {"code": "PAYMENT_NOT_FOUND"}
            else:
                self.assertEqual(200, case["status"])
                expected = (
                    {"id", "customerId", "amount", "currency", "status"} <= data.keys()
                    and type(data.get("amount")) is int
                    and data.get("currency") == "BRL"
                    and data.get("status") in {"AUTHORIZED", "DECLINED", "REFUNDED"}
                )
            self.assertEqual(case["valid"], expected)
