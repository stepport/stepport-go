import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from check_scenarios import check, check_corpus, classify, expression


class MatchingTest(unittest.TestCase):
    def test_literal_punctuation_and_restricted_slots(self):
        patterns = {"value": expression("field {string} equals {int}.")}
        self.assertEqual(classify(r'field "a\"b" equals 0.', patterns), "value")
        for text in ('field "" equals 1.', 'field "a" equals -1.', 'field "a" equals 1!'):
            self.assertEqual(classify(text, patterns), "undefined")
        patterns["custom"] = expression('field "a" equals {int}.')
        self.assertEqual(classify('field "a" equals 1.', patterns), "ambiguous")


class FeatureTest(unittest.TestCase):
    feature = """@needs-bank
Feature: Payments
  Background:
    Given headers
      | name | value |
      | a    | b     |

  @P01
  Scenario: Created
    Then status 201
"""
    forms = [
        {"id": "headers", "pattern": "headers", "argument": "table", "columns": ["name", "value"]},
        {"id": "status", "pattern": "status {int}"},
    ]

    def validate(self, feature, diagnostics=()):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "payments.feature"
            path.write_text(feature, encoding="utf-8")
            return check([path], self.forms, [], diagnostics)

    def test_diagnostics_must_match_the_failing_step(self):
        failure = self.feature.replace("@P01", "@P01 @expected-failure")
        records = [{"scenario": "P01", "step": "status"}]
        self.assertEqual(self.validate(failure, records), 1)
        with self.assertRaisesRegex(ValueError, "without expected failures"):
            self.validate(self.feature, records)
        with self.assertRaisesRegex(ValueError, "final step"):
            self.validate(failure, [{"scenario": "P01", "step": "headers"}])
        with self.assertRaisesRegex(ValueError, "final step"):
            self.validate(failure)

    def test_compiles_background_and_inherits_feature_tags(self):
        self.assertEqual(self.validate(self.feature), 1)

    def test_optional_suites_are_independent_and_require_globally_unique_ids(self):
        pg = {"step": {"id": "postgresql.row", "pattern": "one row"},
              "stepCases": [{"text": "one row", "expected": "postgresql.row"}]}
        redis = {"step": {"id": "redis.record", "pattern": "one record"},
                 "stepCases": [{"text": "one record", "expected": "redis.record"}]}
        replay = self.feature.replace("@P01", "@P30").replace("Created", "Replayed") + "    And one row\n"
        expiry = self.feature.replace("@P01", "@P31").replace("Created", "Expiry") + "    And one record\n"
        with TemporaryDirectory() as directory:
            http, database, cache = (Path(directory) / name for name in ("http.feature", "pg.feature", "redis.feature"))
            http.write_text(self.feature, encoding="utf-8")
            database.write_text(replay, encoding="utf-8")
            cache.write_text(expiry, encoding="utf-8")
            extensions = [([database], pg), ([cache], redis)]
            self.assertEqual(check_corpus([http], self.forms, [], [], extensions), 3)
            with self.assertRaisesRegex(ValueError, "undefined"):
                check_corpus([database], self.forms, [], [], extensions)
            with self.assertRaisesRegex(ValueError, "without scenarios"):
                check_corpus([http], self.forms, [], [], [([], pg)])
            cache.write_text(expiry + "    And one row\n", encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "undefined"):
                check_corpus([http], self.forms, [], [], extensions)
            cache.write_text(expiry.replace("@P31", "@P30"), encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "unique @Pnn"):
                check_corpus([http], self.forms, [], [], extensions)
            database.write_text(replay.replace("@P30", "@P01"), encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "unique @Pnn"):
                check_corpus([http], self.forms, [], [], extensions)

    def test_rejects_invalid_steps_and_metadata(self):
        for old, new, error in [
            ("name | value", "value | name", "columns"),
            ("status 201", "status unknown", "undefined"),
            ("status 201", 'status 201\n      """\n      body\n      """', "unexpected"),
            ("@needs-bank", "", "@needs-"),
            ("@P01", "@P01 @P02", "unique"),
        ]:
            with self.subTest(new=new), self.assertRaisesRegex(ValueError, error):
                self.validate(self.feature.replace(old, new))
