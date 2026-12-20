import json
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from check_scenarios import check, check_corpus, classify, expression, extension_forms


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
        pg = {"step": {"id": "postgresql.row", "pattern": "one row", "example": "one row"},
              "stepCases": [{"text": "one row", "expected": "postgresql.row"}]}
        redis = {"step": {"id": "redis.record", "pattern": "one record", "example": "one record"},
                 "stepCases": [{"text": "one record", "expected": "redis.record"}]}
        replay = (self.feature.replace("@P01", "@P30").replace("@needs-bank", "@needs-postgresql")
                  .replace("Created", "Replayed") + "    And one row\n")
        expiry = (self.feature.replace("@P01", "@P31").replace("@needs-bank", "@needs-redis")
                  .replace("Created", "Expiry") + "    And one record\n")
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


class ExtensionTest(unittest.TestCase):
    data = Path(__file__).resolve().parents[1] / "internal/cataloguetest/testdata"
    feature = (data / "multiple.feature").read_text(encoding="utf-8")

    def setUp(self):
        self.spec = json.loads((self.data / "multiple.json").read_text(encoding="utf-8"))
        directory = TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.http = Path(directory.name) / "http.feature"
        self.optional = Path(directory.name) / "optional.feature"
        self.http.write_text(FeatureTest.feature, encoding="utf-8")

    def validate(self, feature, diagnostics=(), others=()):
        self.optional.write_text(feature, encoding="utf-8")
        return check_corpus([self.http], FeatureTest.forms, [], diagnostics, [([self.optional], self.spec), *others])

    def test_shared_multi_step_fixture(self):
        self.assertEqual([f["id"] for f in extension_forms(self.spec)], ["sample.one", "sample.rows", "sample.body"])
        self.assertEqual(self.validate(self.feature), 2)
        self.spec["stepCases"].pop(1)
        with self.assertRaisesRegex(ValueError, "sample.rows.*missing positive"):
            self.validate(self.feature)

    def test_only_a_complete_example_in_a_passing_scenario_counts(self):
        with self.assertRaisesRegex(ValueError, "requires @needs-sample"):
            self.validate(self.feature.replace("@needs-sample", "@needs-redis"))
        for old, new in [("sample 1", "sample 2"), ("1250", "1251"),
                         ('"""json', '"""yaml'), ('"amount":1250', '"amount":1251')]:
            with self.subTest(old=old), self.assertRaisesRegex(ValueError, "without scenarios"):
                self.validate(self.feature.replace(old, new, 1))
        failure = "@expected-failure " + self.feature
        diagnostics = [{"scenario": "P90", "step": "sample.body"}]
        with self.assertRaisesRegex(ValueError, "without scenarios"):
            self.validate(failure, diagnostics)
        passing = self.feature.replace("@P90", "@P91").replace("all three", "the same")
        second = self.optional.with_name("passing.feature")
        second.write_text(passing, encoding="utf-8")
        extensions = [([self.optional, second], self.spec)]
        self.assertEqual(check_corpus([self.http], FeatureTest.forms, [], diagnostics, extensions), 3)

    def test_optional_shape_and_examples_are_required(self):
        table, doc = self.spec["additionalSteps"]
        for changes in [{"steps": []}, {"step": None}, {"additionalSteps": {}}, {"stepCases": []},
                        {"stepCases": [{"text": "sample 1"}]}, {"step": dict(self.spec["step"], example="")}]:
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                extension_forms(self.spec | changes)
        for form in [dict(table, columns=["", "value"]), dict(table, exampleTable=[table["columns"]]),
                     dict(table, exampleTable=[table["columns"], ["short"]]), dict(table, argument="rows"),
                     dict(doc, exampleDoc={"content": "no media type"}), dict(doc, columns=[]),
                     dict(doc, id="another.body")]:
            with self.subTest(form=form), self.assertRaises(ValueError):
                extension_forms(self.spec | {"additionalSteps": [form]})

    def test_duplicate_and_unregistered_forms(self):
        self.spec["additionalSteps"].append(self.spec["step"])
        with self.assertRaisesRegex(ValueError, "unique"):
            self.validate(self.feature)
        self.spec["additionalSteps"].pop()
        self.spec["additionalSteps"][0]["pattern"] = "sample {int}"
        with self.assertRaisesRegex(ValueError, "duplicate"):
            self.validate(self.feature)
        self.spec["additionalSteps"][0]["pattern"] = "sample {invalid}"
        with self.assertRaisesRegex(ValueError, "unsupported slot"):
            self.validate(self.feature)
        self.spec["additionalSteps"][0]["pattern"] = "sample other"
        with self.assertRaisesRegex(ValueError, "undefined"):
            self.validate(self.feature)

    def test_overlap_only_visible_in_the_combined_catalogue(self):
        another = {"step": {"id": "other.id", "pattern": "sample 1", "example": "sample 1"},
                   "stepCases": [{"text": "sample 1", "expected": "other.id"}]}
        other = self.http.with_name("another.feature")
        other.write_text("@needs-other\nFeature: Other\n  @P91\n  Scenario: Also valid\n    Given sample 1\n",
                         encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "ambiguous"):
            self.validate(self.feature, others=[([other], another)])
