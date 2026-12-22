"""Tests for the TrueNAS translator. Fixtures in testdata/ are unmodified truenas/apps files.

    python3 -m unittest discover -s tools/truenas
"""
import pathlib
import sys
import unittest

import yaml

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
from render import Meta, chart_yaml, values_yaml  # noqa: E402
from sources import Sources, split_args  # noqa: E402
from translate import translate  # noqa: E402

DATA = pathlib.Path(__file__).resolve().parent / "testdata"


def fixture(app: str):
    d = DATA / app
    return translate(app, (d / "ix_values.yaml").read_text(), (d / "questions.yaml").read_text(),
                     (d / "templates" / "docker-compose.yaml").read_text())


def meta(name: str, version: str = "1.2.3") -> Meta:
    return Meta(name, "community", "Radarr", "Movie manager.", version, "6.0.4", "https://radarr.video",
                f"https://media.sys.truenas.net/apps/{name}/icons/icon.png", ["media"])


class TranslateFixtures(unittest.TestCase):
    def test_it_tools_simple_app(self):
        s = fixture("it-tools")
        self.assertEqual(s.blockers, [])
        self.assertEqual(s.image, "ghcr.io/corentinth/it-tools")
        self.assertIn("@sha256:", s.tag)
        self.assertEqual(s.port, 80)
        self.assertIn("NET_BIND_SERVICE", s.caps)

    def test_radarr_user_port_volume_env(self):
        s = fixture("radarr")
        self.assertEqual(s.blockers, [])
        self.assertTrue(s.run_as_user)
        self.assertEqual((s.uid, s.gid), (568, 568))
        self.assertEqual(s.port, 30025)
        self.assertEqual(s.env["RADARR__SERVER__PORT"], "30025")
        self.assertEqual(s.env["PUID"], "568")
        self.assertEqual([(v.name, v.path, v.temp) for v in s.volumes], [("config", "/config", False)])

    def test_ntfy_format_filter_and_http_port_over_https(self):
        s = fixture("ntfy")
        self.assertEqual(s.env["NTFY_CACHE_FILE"], "/var/ntfy/cache.db")
        self.assertEqual(s.env["NTFY_LISTEN_HTTP"], ":30184")
        self.assertEqual(s.port, 30184)

    def test_anki_inline_tmpfs_becomes_empty_dir(self):
        temp = {v.path for v in fixture("anki-sync-server").volumes if v.temp}
        self.assertEqual(temp, {"/var/log/anki", "/var/lib/anki"})

    def test_plex_image_selector_alternatives_are_not_extra_containers(self):
        s = fixture("plex")
        self.assertEqual(s.image, "plexinc/pms-docker")
        self.assertFalse(any("several" in b or "extra container" in b for b in s.blockers), s.blockers)

    def test_dozzle_socket_on_by_default_blocks(self):
        self.assertIn("needs the Docker socket (on by default)", fixture("dozzle").blockers)

    def test_blocked_apps(self):
        self.assertIn("mounts a host path", fixture("glances").blockers)
        self.assertIn("needs capability SYS_PTRACE", fixture("glances").blockers)
        self.assertIn("needs the Docker socket", fixture("arcane").blockers)
        self.assertIn("needs postgres (extra container)", fixture("adventurelog").blockers)


class Expressions(unittest.TestCase):
    src = Sources([{"variable": "network", "schema": {"attrs": [
        {"variable": "web_port", "schema": {"attrs": [
            {"variable": "port_number", "schema": {"default": 8080}}]}}]}}], {"path": "/data"})

    def test_resolve(self):
        self.assertEqual(self.src.resolve('"plain"'), ("plain", True))
        self.assertEqual(self.src.resolve("values.consts.path"), ("/data", True))
        self.assertEqual(self.src.resolve("values.network.web_port.port_number"), ("8080", True))
        self.assertEqual(self.src.resolve("values.run_as.user"), ("568", True))
        self.assertFalse(self.src.resolve("values.app.password")[1])
        self.assertFalse(self.src.resolve("values.consts.path ~ '/x'")[1])

    def test_format(self):
        self.assertEqual(self.src.resolve('"%s/db"|format(values.consts.path)'), ("/data/db", True))
        self.assertEqual(self.src.resolve('":%d"|format(values.network.web_port.port_number)'), (":8080", True))
        self.assertFalse(self.src.resolve('"%s:%s"|format(values.consts.path)')[1])

    def test_list_and_split(self):
        self.assertEqual(split_args('"a", [1, 2], {"k": "v, w"}'), ['"a"', "[1, 2]", '{"k": "v, w"}'])
        self.assertEqual(self.src.list('["--port", values.network.web_port.port_number]'),
                         (["--port", "8080"], True))
        self.assertEqual(self.src.list('["--x", values.app.secret]'), ([], False))


class Render(unittest.TestCase):
    def test_chart_yaml(self):
        doc = yaml.safe_load(chart_yaml(meta("radarr")))
        self.assertEqual((doc["name"], doc["version"], doc["appVersion"]), ("radarr", "1.2.3", "6.0.4"))
        self.assertEqual(doc["annotations"]["homelab-apps/tier"], "generated")
        self.assertEqual(doc["dependencies"][0]["repository"], "file://../../../charts/library/common")
        self.assertTrue(doc["icon"].startswith("https://media.sys.truenas.net/"))

    def test_chart_yaml_rejects_non_semver_and_foreign_icon(self):
        with self.assertRaises(ValueError):
            chart_yaml(meta("radarr", "v2"))
        m = meta("radarr")
        m.icon = "https://evil.example.com/icon.png"
        self.assertNotIn("icon", yaml.safe_load(chart_yaml(m)))

    def test_values_yaml(self):
        text = values_yaml(meta("radarr"), fixture("radarr"), "abc1234")
        doc = yaml.safe_load(text)
        self.assertFalse(doc["ingress"]["enabled"])
        self.assertEqual(doc["service"]["ports"]["http"]["port"], 30025)
        self.assertEqual(doc["persistence"]["config"], {"mountPath": "/config", "size": "5Gi"})
        self.assertEqual(doc["podSecurityContext"]["runAsUser"], 568)
        self.assertEqual(doc["securityContext"]["capabilities"]["drop"], ["ALL"])
        self.assertNotIn("TZ", doc["env"])
        self.assertIn("truenas/apps abc1234", text)


if __name__ == "__main__":
    unittest.main()
