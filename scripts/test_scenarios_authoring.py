import os
import subprocess
import unittest
from unittest.mock import patch

from compare_http_authoring import CANDIDATE, RELEASE, archived, checkout, comparison, fixture_paths, measure, sample, table_rows
from measure_http_baseline import ROOT


class AuthoringTest(unittest.TestCase):
    def test_counts_setup_shared_by_scenarios_and_only_selected_table(self):
        text = """@example
Feature: Check the service
  Background:
    Given start

  @P01
  Scenario: Skip this one
    Then status 400

  @P02 @another
  Scenario: Keep this one
    When headers
      | name | value |
      | A    | B     |

    Then status 201
"""
        forms = {"start": {"pattern": "start"}, "status": {"pattern": "status {int}"},
                 "headers": {"pattern": "headers", "argument": "table", "columns": ["name", "value"]}}
        self.assertEqual(sample("test.feature", text, forms, "P01"), (["start", "status"], 7))
        self.assertEqual(sample("test.feature", text, forms, "P02"), (["start", "headers", "status"], 10))
        for broken in (text.replace("@P02", "@P01"), text.replace("@P01", "@P03")):
            with self.assertRaisesRegex(ValueError, "expected one P01"):
                sample("test.feature", broken, forms, "P01")

    def test_candidate_keeps_setup_but_counts_shared_fixtures_once(self):
        current = checkout(ROOT)
        rows = dict(measure(current))
        self.assertEqual(rows["P01+P16"], (18, 9, 28, 16, 44))
        self.assertEqual(rows["P49"], (31, 18, 42, 9, 51))
        self.assertEqual(len(fixture_paths("P01+P16")), 4)
        current["acceptance/fixtures/mocks/get-customer.yaml"] += "\n# one shared line\n"
        changed = dict(measure(current))
        self.assertEqual(changed["P01+P16"], (18, 9, 28, 17, 45))
        self.assertEqual(changed["P10"], rows["P10"])

    @patch("compare_http_authoring.archived")
    def test_changed_starting_data_stops_the_comparison(self, files):
        original = checkout(ROOT)
        files.side_effect = [original, original | {"acceptance/stepport.yaml": "different"}]
        with self.assertRaisesRegex(ValueError, "changed comparison input"):
            comparison()

    @patch("compare_http_authoring.extract")
    def test_missing_commit_never_falls_back_to_current_checkout(self, extract):
        extract.side_effect = subprocess.CalledProcessError(1, ["git", "archive"])
        with self.assertRaisesRegex(ValueError, "full clone"):
            archived(CANDIDATE)

    def test_reproduce_both_guides_when_commits_are_local(self):
        for revision in (RELEASE, CANDIDATE):
            if subprocess.run(["git", "cat-file", "-e", revision], cwd=ROOT, capture_output=True,
                              env=dict(os.environ, GIT_NO_LAZY_FETCH="1")).returncode:
                self.skipTest(f"no local {revision}")
        baseline, candidate = comparison()
        self.assertEqual(baseline["P49"], (23, 16, 34, 9, 43))
        self.assertEqual([task for task in baseline if baseline[task] != candidate[task]], ["P49"])
        for language in ("en", "pt-BR"):
            guide = (ROOT / "docs" / language / "author-review.md").read_text(encoding="utf-8")
            self.assertIn("\n".join(table_rows(baseline, candidate)), guide)
