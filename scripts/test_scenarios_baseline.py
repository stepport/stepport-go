import csv
import io
import subprocess
import tarfile
import unittest
from unittest.mock import patch

from measure_http_baseline import ROOT, TAG, distribution, feature_rows, release_files, report


class BaselineTest(unittest.TestCase):
    feature = """@expected-failure
Feature: Failed lookups
  Background:
    Given headers
      | name | value |
      | A    | B     |

  @P25
  Scenario: Missing
    Then status 404
    And status 400

  @P26
  Scenario: Denied
    Then status 403
"""
    forms = {
        "headers": {"pattern": "headers", "argument": "table", "columns": ["name", "value"]},
        "status": {"pattern": "status {int}"},
    }

    def test_expands_background_inherits_failure_and_counts_forms_by_id(self):
        rows = list(feature_rows("test.feature", self.feature, self.forms))
        self.assertEqual(rows, [
            ("P25", True, ["headers", "status", "status"]),
            ("P26", True, ["headers", "status"]),
        ])

    def test_rejects_undefined_ambiguous_and_malformed_steps(self):
        for text, forms, reason in [
            (self.feature.replace("404", "-1"), self.forms, "undefined"),
            (self.feature, self.forms | {"duplicate": {"pattern": "status 404"}}, "ambiguous"),
            (self.feature.replace("name | value", "value | name"), self.forms, "columns"),
        ]:
            with self.subTest(reason=reason), self.assertRaisesRegex(ValueError, reason):
                list(feature_rows("test.feature", text, forms))

    def test_measurements_keep_full_payment_ids(self):
        text = self.feature.replace("@P25", "@P99").replace("@P26", "@P100")
        rows = feature_rows("test.feature", text, self.forms)
        self.assertEqual([label for label, _, _ in rows], ["P99", "P100"])
        with self.assertRaisesRegex(ValueError, "payment ID"):
            list(feature_rows("test.feature", text.replace("@P100", "@P0100"), self.forms))

    def test_one_rare_form_excludes_the_entire_scenario_from_top_ten_coverage(self):
        common = list("abcdefghij")
        lines = distribution({"P01": common, "P02": common + ["rare"]})
        self.assertIn("Top 10: 20/21 steps, 1/2 complete scenarios (P01)", lines)

    @patch("measure_http_baseline.subprocess.run")
    def test_missing_or_moved_tag_never_falls_back_to_the_checkout(self, run):
        run.return_value.returncode = 1
        with self.assertRaisesRegex(ValueError, "local v0.5.0"):
            release_files()
        archive = io.BytesIO()
        with tarfile.open(fileobj=archive, mode="w", pax_headers={"comment": "0" * 40}) as tar:
            tar.addfile(tarfile.TarInfo("untrusted"))
        run.return_value.returncode = 0
        run.return_value.stdout = archive.getvalue()
        with self.assertRaisesRegex(ValueError, "expected v0.5.0 at"):
            release_files()

    def test_original_release_when_tag_is_local(self):
        # Shallow CI clones run the independent counting tests without fetching any history.
        tag = subprocess.run(["git", "show-ref", "--verify", "--quiet", f"refs/tags/{TAG}"], cwd=ROOT)
        if tag.returncode:
            self.skipTest(f"no local {TAG} tag")
        lines = report(release_files()).splitlines()
        for expected in (
            "HTTP excluding intentional failures: 72 scenarios, 889 steps, 93 distinct IDs",
            "Top 10: 569/889 steps, 7/72 complete scenarios (P02, P08, P19, P22, P23, P36, P38)",
            "Intentional failures P25, P26, P27: 3 scenarios, 11 steps, 6 distinct IDs",
            "All HTTP: 75 scenarios, 900 steps, 93 distinct IDs",
            "Optional storage: 2 scenarios, 48 steps, 12 distinct IDs",
            "health: 3 / 3", "P01: 8 / 7", "P16: 10 / 8", "P27: 4 / 4",
            "P10: 22 / 19", "P14: 28 / 14", "P49: 23 / 16",
        ):
            self.assertIn(expected, lines)

        with (ROOT / "examples/http-comparison.csv").open(encoding="utf-8", newline="") as sheet:
            rows = list(csv.DictReader(sheet))
        references = [row for row in rows if row["source"] == "corpus"]
        self.assertEqual([r["reference"] for r in references],
                         ["health", "P01+P16", "P27", "P10", "P14", "P49"])
        for row in references:
            self.assertEqual(row["variant"], TAG)
            self.assertIn(f"Playground {row['service_commit']}", lines)
            self.assertIn(f"{row['reference']}: {row['steps']} / {row['distinct_ids']}", lines)
            trials = [r for r in rows if r["source"] == "session" and r["task"] == row["task"]]
            self.assertEqual([r["variant"] for r in trials], [TAG, "candidate"])
            for trial in trials:
                self.assertEqual(trial["reference"], row["reference"])
                self.assertEqual(trial["service_commit"], row["service_commit"])
                self.assertTrue(all(value == "" for value in list(trial.values())[5:]))
