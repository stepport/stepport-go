"""Check that a consumer cannot silently discard a duplicate completion."""

import unittest

from check_consumer import snippet_export


class SnippetExportTests(unittest.TestCase):
    def test_plain_and_guided_prefixes(self):
        entries = snippet_export('{"starter.health":{"prefix":"sp-health"},'
                                 '"s3.match":{"prefix":["sp-s3-match","sp-objects-match"]}}')
        self.assertEqual(entries["starter.health"]["prefix"], "sp-health")
        self.assertEqual(entries["s3.match"]["prefix"], ["sp-s3-match", "sp-objects-match"])

    def test_duplicate_json_keys(self):
        for text in (
            '{"s3.present":{"prefix":"first"},"s3.present":{"prefix":"second"}}',
            '{"s3.absent":{"prefix":"first","prefix":"second"}}',
        ):
            with self.subTest(text=text), self.assertRaisesRegex(SystemExit, "duplicate snippet"):
                snippet_export(text)

    def test_collisions_with_aliases_and_starters(self):
        for text in (
            '{"s3.match":{"prefix":["sp-s3-match","sp-s3-match"]}}',
            '{"starter.health":{"prefix":"sp-health"},"s3.match":{"prefix":["sp-s3-match","sp-health"]}}',
            '{"s3.match":{"prefix":["sp-s3-match","sp-objects-match"]},"other":{"prefix":"sp-objects-match"}}',
        ):
            with self.subTest(text=text), self.assertRaisesRegex(SystemExit, "duplicate editor prefix"):
                snippet_export(text)

    def test_invalid_export_is_rejected_without_echoing_it(self):
        for text in ('private-invalid', '[]', '{"s3.match":{}}', '{"s3.match":{"prefix":[]}}',
                     '{"s3.match":{"prefix":["private-one",42]}}'):
            with self.subTest(text=text), self.assertRaises(SystemExit) as error:
                snippet_export(text)
            self.assertNotIn("private-", str(error.exception))
