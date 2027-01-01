"""Protect the release inputs and the two additive differences under review."""

import io
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch

from check_scenarios import payment_id, scenarios
from compare_s3 import ROOT, compare, compare_sources, extract_release


class S3CompatibilityTest(unittest.TestCase):
    def test_original_contracts_and_all_98_ids(self):
        with tempfile.TemporaryDirectory() as tmp:
            release = Path(tmp)
            extract_release(release)
            compare_sources(release, ROOT)
            ids = [payment_id([tag["name"] for tag in case["tags"]], path)
                   for path in (release / "acceptance").rglob("*.feature") for case in scenarios(path)]
            self.assertEqual(sorted(ids), [f"P{n:02d}" for n in range(1, 99)])
            for name in ("spec/config.json", "spec/rabbitmq.json", "acceptance/notifications.yaml",
                         "acceptance/redis/features/reports.feature", "examples/http/stepport.yaml"):
                with self.subTest(name=name):
                    source = release / name
                    original = source.read_bytes()
                    source.write_bytes(original + b"private-change")
                    with self.assertRaisesRegex(SystemExit, name):
                        compare_sources(release, ROOT)
                    source.write_bytes(original)

    def test_extra_legacy_feature(self):
        with tempfile.TemporaryDirectory() as tmp:
            release = Path(tmp) / "v0.8.0"
            candidate = Path(tmp) / "candidate"
            extra = candidate / "acceptance/redis/features/extra.feature"
            extra.parent.mkdir(parents=True)
            extra.write_text("@expected-failure\nFeature: Extra\n")
            with self.assertRaisesRegex(SystemExit, "features in redis"):
                compare_sources(release, candidate)

    @patch("compare_s3.subprocess.run")
    def test_missing_and_moved_tags(self, run):
        with tempfile.TemporaryDirectory() as tmp:
            run.return_value.returncode = 1
            with self.assertRaisesRegex(SystemExit, "v0.8.0 tag"):
                extract_release(tmp)
            stream = io.BytesIO()
            with tarfile.open(fileobj=stream, mode="w", pax_headers={"comment": "0" * 40}) as archive:
                archive.addfile(tarfile.TarInfo("unexpected"))
            run.return_value.returncode = 0
            run.return_value.stdout = stream.getvalue()
            with self.assertRaisesRegex(SystemExit, "unexpected v0.8.0 commit"):
                extract_release(tmp)
            self.assertFalse(list(Path(tmp).iterdir()))

    def test_only_the_catalogue_hint_and_spec_accessor_may_change(self):
        old = {"usage": "add postgresql, rabbitmq or redis offline", "./spec": "func StepFamilies() string",
               "snippets": "original"}
        new = {"usage": "add postgresql, rabbitmq, redis or s3 offline",
               "./spec": "func S3Catalogue() string\nfunc StepFamilies() string", "snippets": "original"}
        compare(old, new)
        for key in new:
            with self.subTest(key=key), self.assertRaises(SystemExit) as err:
                compare(old, new | {key: new[key] + "private-change"})
            self.assertNotIn("private-change", str(err.exception))
        with self.assertRaisesRegex(SystemExit, "inventory"):
            compare(old, {"usage": new["usage"]})
