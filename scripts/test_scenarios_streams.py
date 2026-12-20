"""Verify the portable logical records independently of network read boundaries."""

import json
from pathlib import Path
import re
import unittest

from check_scenarios import scenarios


def unique_object(pairs):
    fields = dict(pairs)
    if len(fields) != len(pairs):
        raise ValueError("duplicate key")
    return fields


def decode_record(text):
    try:
        return json.loads(text, object_pairs_hook=unique_object)
    except ValueError:
        raise ValueError("invalid record JSON") from None


def records(case):
    payload = case["input"].encode()
    stream_limit = case.get("bytes", 8 << 20)
    max_record = case.get("recordBytes", 64 << 10)
    sse = case["format"] == "sse"
    # Split on complete logical lines without using the Go parser.
    position, size = 0, 0
    event, last_id, parts = "", "", []
    for match in re.finditer(rb"([^\r\n]*)(\r\n|\r|\n|$)", payload):
        if match.end() == position:
            break
        if match.end() > stream_limit:
            raise ValueError("stream byte limit exceeded")
        line, delimiter = match.groups()
        size += len(line)
        if size > max_record:
            raise ValueError("record byte limit exceeded")
        text = line.decode("utf-8-sig" if sse and not position else "utf-8")
        position = match.end()
        if not sse:
            if delimiter == b"\r":
                raise ValueError("invalid NDJSON delimiter")
            if text:
                yield {"value": decode_record(text)}
            size = 0
            continue
        if not text and delimiter:
            if parts:
                yield {"kind": event or "message", "id": last_id, "value": decode_record("\n".join(parts))}
            event, size, parts = "", 0, []
        else:
            field, _, value = text.partition(":")
            value = value.removeprefix(" ")
            if field == "data":
                parts.append(value)
            elif field == "event":
                event = value
            elif field == "id" and "\x00" not in value:
                last_id = value


class StreamTest(unittest.TestCase):
    def test_stream_cases(self):
        cases = json.loads(Path("spec/http-streams.json").read_text(encoding="utf-8"))
        self.assertTrue(cases)
        for case in cases:
            with self.subTest(case=case["name"]):
                observed, failure = [], None
                try:
                    observed.extend(records(case))
                except ValueError as error:
                    failure = str(error)
                self.assertEqual(observed, case.get("records", []))
                self.assertEqual(failure, case.get("error"))

    def test_guide_examples(self):
        feature = Path("acceptance/features/streams.feature")
        examples = {step["text"] for case in scenarios(feature) for step in case["steps"]}
        guide = Path("docs/en/http-streams.md").read_text(encoding="utf-8")
        steps = re.findall(r"^(?:Given|When|Then|And) (.+)$", guide, re.MULTILINE)
        self.assertTrue(steps)
        for step in steps:
            self.assertIn(step, examples)
