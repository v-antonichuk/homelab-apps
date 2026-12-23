"""Install-form questions for the App Store, from the TrueNAS questions.yaml an env var reads.

An env var set straight from a question (`add_env("KEY", values.app.field)`) becomes a form field. Ports
(`values.network.*`) are left out: the chart's Service port is fixed. Constants and run_as are not questions.
"""
from __future__ import annotations

import re
from typing import Any

REF = re.compile(r"^values\.([a-z0-9_]+(?:\.[a-z0-9_]+)+)$")
SKIP_ROOTS = {"network", "consts", "run_as", "storage", "resources", "ix_volumes"}
TYPES = {"string": "string", "uri": "string", "int": "integer", "boolean": "boolean"}
BREAK = re.compile(r"\s*</?br\s*/?>\s*", re.I)
LIMITS = {"min": "minimum", "max": "maximum", "min_length": "minLength", "max_length": "maxLength"}


def leaf(questions: list[dict], path: list[str]) -> tuple[dict | None, str]:
    """The question at a dotted path and the label of the group holding it."""
    qs, group = questions, ""
    for i, part in enumerate(path):
        match = next((q for q in qs if q.get("variable") == part), None)
        if match is None:
            return None, ""
        if i == len(path) - 1:
            return match, group
        group = match.get("label") or match.get("group") or group
        qs = (match.get("schema") or {}).get("attrs") or []
    return None, ""


def field(env: str, expr: str, questions: list[dict]) -> dict[str, Any] | None:
    """The form field for env when expr is a plain reference to a user question, else None."""
    m = REF.match(expr.strip())
    if not m or m.group(1).split(".")[0] in SKIP_ROOTS:
        return None
    q, group = leaf(questions, m.group(1).split("."))
    schema = (q or {}).get("schema") or {}
    kind = TYPES.get(schema.get("type", ""))
    if q is None or kind is None or schema.get("hidden"):
        return None
    out: dict[str, Any] = {"env": env, "label": q.get("label") or env, "type": kind}
    text = BREAK.sub("\n", q.get("description") or "").strip()
    for key, value in (("group", group), ("description", text),
                       ("default", schema.get("default"))):
        if value not in (None, ""):
            out[key] = value
    if schema.get("required"):
        out["required"] = True
    if schema.get("private"):
        out["private"] = True
    if schema.get("type") == "uri":
        out["format"] = "uri"
    for key, name in LIMITS.items():
        if isinstance(schema.get(key), int) and not isinstance(schema.get(key), bool):
            out[name] = schema[key]
    choices = [c.get("value") for c in schema.get("enum") or [] if isinstance(c, dict)]
    if choices:
        out["enum"] = choices
    return out
