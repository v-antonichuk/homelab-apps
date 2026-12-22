"""Write a translated TrueNAS app as a homelab-apps chart (Chart.yaml + values.yaml)."""
from __future__ import annotations

import re
from dataclasses import dataclass
from urllib.parse import urlparse

import yaml

from translate import Spec

COMMON_VERSION = "0.2.0"
COMMON_REPO = "file://../../../charts/library/common"
MEDIA_HOST = "media.sys.truenas.net"
SEMVER = re.compile(r"^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$")


class _Dumper(yaml.SafeDumper):
    """Indent list items under their key, as yamllint and the curated charts do."""

    def increase_indent(self, flow=False, indentless=False):
        return super().increase_indent(flow, False)


def dump(doc: dict) -> str:
    return yaml.dump(doc, Dumper=_Dumper, sort_keys=False, width=100, allow_unicode=True)


@dataclass
class Meta:
    name: str
    train: str
    title: str
    description: str
    version: str
    app_version: str
    home: str
    icon: str
    categories: list[str]


def https_url(raw: str, host: str = "") -> str:
    url = urlparse(raw or "")
    if url.scheme != "https" or not url.netloc or (host and url.hostname != host):
        return ""
    return raw


def category(meta: Meta) -> str:
    first = (meta.categories or ["other"])[0]
    return first.replace("-", " ").replace("_", " ").title()


def chart_yaml(meta: Meta) -> str:
    if not SEMVER.match(meta.version):
        raise ValueError(f"{meta.name}: TrueNAS version {meta.version!r} is not semver")
    doc = {
        "apiVersion": "v2",
        "name": meta.name,
        "description": " ".join((meta.description or meta.title).split())[:300],
        "type": "application",
        "version": meta.version,
        "appVersion": str(meta.app_version or meta.version),
    }
    if home := https_url(meta.home):
        doc["home"] = home
    if icon := https_url(meta.icon, MEDIA_HOST):
        doc["icon"] = icon
    doc["sources"] = [f"https://github.com/truenas/apps/tree/master/ix-dev/{meta.train}/{meta.name}"]
    if meta.categories:
        doc["keywords"] = list(meta.categories)
    doc["dependencies"] = [{"name": "common", "version": COMMON_VERSION, "repository": COMMON_REPO}]
    doc["annotations"] = {
        "homelab-apps/display-name": meta.title or meta.name,
        "homelab-apps/category": category(meta),
        "homelab-apps/tier": "generated",
        "homelab-apps/source": f"truenas/{meta.train}",
    }
    return "---\n" + dump(doc)


def values_yaml(meta: Meta, spec: Spec, commit: str) -> str:
    values: dict = {"image": {"repository": spec.image, "tag": spec.tag}}
    if spec.command:
        values["command"] = spec.command
    if spec.args:
        values["args"] = spec.args
    # TZ comes from global.timezone (common library); TrueNAS leaves it empty for the same reason.
    env = {k: v for k, v in spec.env.items() if not (k == "TZ" and v == "")}
    if env:
        values["env"] = env
    values["service"] = {"ports": {"http": {"port": spec.port}}}
    values["ingress"] = {"enabled": False}
    persistence = {}
    for vol in spec.volumes:
        if vol.temp:
            persistence[vol.name] = {"type": "emptyDir", "mountPath": vol.path}
        else:
            persistence[vol.name] = {"mountPath": vol.path, "size": "5Gi"}
    if persistence:
        values["persistence"] = persistence
    pod = {"fsGroup": spec.gid, "fsGroupChangePolicy": "OnRootMismatch"} if spec.gid else {}
    if spec.run_as_user:
        pod.update({"runAsUser": spec.uid, "runAsGroup": spec.gid})
    if pod:
        values["podSecurityContext"] = pod
    caps: dict = {"drop": ["ALL"]}
    if spec.caps:
        caps["add"] = sorted(set(spec.caps))
    values["securityContext"] = {"capabilities": caps}

    head = [
        f"# {meta.title or meta.name}: generated from the TrueNAS apps catalog",
        f"# ({meta.train}/{meta.name} {meta.version}, truenas/apps {commit}) by tools/truenas/generate.py.",
        "# Unverified: review before relying on it. Regenerate instead of editing; put overrides in",
        "# clusters/<cluster>/<app>.yaml. Ingress is off: enable it once the app has a login.",
        "# All keys and defaults: charts/library/common/templates/_defaults.tpl",
    ]
    if spec.warnings:
        head.append("# Not carried over from TrueNAS (set these yourself if the app needs them):")
        head += [f"#   - {w}" for w in dict.fromkeys(spec.warnings)]
    body = dump(values)
    return "---\n" + "\n".join(head) + "\n" + body
