"""Exercise the v0.7.0 reference in the full-history scenario job."""

from pathlib import Path
import tempfile
import unittest

from check_scenarios import scenarios
from compare_messaging import compare_sources, extract_release


class MessagingBaselineTest(unittest.TestCase):
    def test_released_http_and_storage_corpus(self):
        with tempfile.TemporaryDirectory() as tmp:
            baseline = Path(tmp)
            extract_release(baseline)
            compare_sources(baseline)
            for folder, expected in (("features", 75), ("redis/features", 6), ("postgresql/features", 4)):
                files = (baseline / "acceptance" / folder).rglob("*.feature")
                self.assertEqual(sum(len(scenarios(path)) for path in files), expected)
