"""Tests for App Store form questions (questions.py), on unmodified truenas/apps fixtures.

    python3 -P -m unittest discover -s tools/truenas
"""
import pathlib
import sys
import unittest

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
from questions import field  # noqa: E402
from test_truenas import fixture  # noqa: E402


def by_env(app: str) -> dict:
    return {q["env"]: q for q in fixture(app).questions}


class QuestionFixtures(unittest.TestCase):
    def test_adventurelog_secrets_are_private_and_required(self):
        q = by_env("adventurelog")
        self.assertEqual(list(q), ["SECRET_KEY", "DJANGO_ADMIN_USERNAME", "DJANGO_ADMIN_PASSWORD",
                                   "DJANGO_ADMIN_EMAIL", "PGPASSWORD"])
        self.assertEqual(q["DJANGO_ADMIN_PASSWORD"]["label"], "Initial Admin Password")
        self.assertTrue(q["DJANGO_ADMIN_PASSWORD"]["private"])
        self.assertTrue(q["DJANGO_ADMIN_PASSWORD"]["required"])
        self.assertNotIn("private", q["DJANGO_ADMIN_USERNAME"])
        self.assertEqual(q["SECRET_KEY"]["group"], "AdventureLog Configuration")

    def test_constants_are_not_questions(self):
        self.assertNotIn("PGHOST", by_env("adventurelog"))
        self.assertNotIn("PGDATABASE", by_env("adventurelog"))

    def test_ports_and_expressions_are_not_questions(self):
        self.assertEqual(fixture("anki-sync-server").questions, [])
        self.assertNotIn("RADARR__SERVER__PORT", by_env("radarr"))

    def test_default_and_description_are_kept(self):
        q = by_env("radarr")["RADARR__APP__INSTANCENAME"]
        self.assertEqual(q["default"], "Radarr")
        self.assertEqual(q["description"], "The name of the Radarr instance.")
        self.assertEqual(q["type"], "string")

    def test_uri_becomes_string_with_format(self):
        q = by_env("ntfy")["NTFY_BASE_URL"]
        self.assertEqual((q["type"], q["format"]), ("string", "uri"))
        self.assertIn("https://ntfy.example.com", q["description"])

    def test_optional_private_token(self):
        q = by_env("plex")["PLEX_CLAIM"]
        self.assertTrue(q["private"])
        self.assertNotIn("required", q)
        self.assertNotIn("run_as", str(by_env("plex")))


class QuestionField(unittest.TestCase):
    QS = [{"variable": "app", "label": "", "group": "App Configuration", "schema": {"type": "dict", "attrs": [
        {"variable": "mode", "label": "Mode", "description": "First line.</br>\nSecond line.",
         "schema": {"type": "string", "default": "a", "enum": [{"value": "a", "description": "A"},
                                                              {"value": "b", "description": "B"}]}},
        {"variable": "workers", "label": "Workers", "schema": {"type": "int", "min": 1, "max": 8}},
        {"variable": "secret", "label": "Hidden", "schema": {"type": "string", "hidden": True}},
        {"variable": "extra", "label": "Extra", "schema": {"type": "list"}},
    ]}}]

    def test_enum_limits_and_line_breaks(self):
        mode = field("MODE", "values.app.mode", self.QS)
        self.assertEqual(mode["enum"], ["a", "b"])
        self.assertEqual(mode["description"], "First line.\nSecond line.")
        self.assertEqual(mode["group"], "App Configuration")
        workers = field("WORKERS", "values.app.workers", self.QS)
        self.assertEqual((workers["type"], workers["minimum"], workers["maximum"]), ("integer", 1, 8))

    def test_unusable_references(self):
        for expr in ("values.app.secret", "values.app.extra", "values.app.missing", "values.app",
                     '"literal"', "values.app.mode ~ 'x'", "values.network.web_port.port_number"):
            self.assertIsNone(field("X", expr, self.QS), expr)


if __name__ == "__main__":
    unittest.main()
