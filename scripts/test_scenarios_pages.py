"""Check the portable pagination and Location examples without a service."""

import json
from pathlib import Path
import re
import unittest
from urllib.parse import urljoin, urlsplit


CASES = json.loads((Path(__file__).resolve().parents[1] / "spec/http-pages.json").read_text(encoding="utf-8"))


def complete(case):
    """The examples use only direct child selectors. Compare in received order."""
    plan = case["plan"]
    ids = plan["ids"]
    if not 1 <= plan["pageCount"] <= 100 or len(set(ids)) != len(ids):
        return False
    if plan.get("sortIDs"):
        ids = sorted(ids)
    keys = [plan.get(k, default) for k, default in
            [("items", "$.items"), ("id", "$.id"), ("next", "$.nextCursor")]]
    if not all(k.startswith("$.") for k in keys):
        return False
    rows, identifier, token = (k[2:] for k in keys)
    seen, got, cursor = set(), [], ""
    budget = plan.get("maxBytes", 8 << 20)
    for page in case["pages"]:
        if page.get("expectedCursor", "") != cursor or "body" not in page:
            return False
        body = page["body"]
        budget -= len(json.dumps(body, separators=(",", ":")).encode())
        if budget < 0 or not isinstance(body.get(rows), list):
            return False
        cursor = body.get(token)
        if not isinstance(cursor, str) or cursor in seen or (cursor and not body[rows]):
            return False
        if re.search(r"[\s:/\\]", cursor):
            return False
        seen.add(cursor)
        got.extend(item[identifier] for item in body[rows])
    return cursor == "" and got == ids and len(case["pages"]) == plan["pageCount"]


class ReadCases(unittest.TestCase):
    def test_pages(self):
        for case in CASES["pages"]:
            with self.subTest(case["name"]):
                self.assertEqual(complete(case), "error" not in case)

    def test_location(self):
        base = CASES["locationBase"]
        source = urlsplit(base)
        for case in CASES["locations"]:
            raw = case["header"]
            result = urljoin(base, raw)
            dest = urlsplit(result)
            if (not raw or raw.startswith("//") or re.search(r"[\s#\\]|%(?![a-fA-F0-9]{2})", raw)
                    or (dest.scheme, dest.netloc) != (source.scheme, source.netloc)):
                result = None
            self.assertEqual(result, case["want"])

    def test_poll(self):
        for case in CASES["poll"]:
            with self.subTest(case["name"]):
                terminal = False
                for read in case["reads"]:
                    self.assertFalse(terminal)
                    terminal = (read.get("status", 200) == 200 and read.get("state") == "COMPLETED")
                self.assertEqual(terminal, "error" not in case)
