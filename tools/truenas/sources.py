"""Resolve TrueNAS template expressions to fixed values.

Port of bedrock-console internal/store/questions.go. A `values.*` reference resolves only when its value
is fixed: a const from ix_values.yaml, run_as, or a questions.yaml default. Anything else is unreadable.
"""
from __future__ import annotations

import re
from dataclasses import dataclass, field
from typing import Any

import yaml

_UNSAFE_REF = re.compile(r"[ |~()\[\]+]")
_FORMAT = re.compile(r"""^("[^"]*"|'[^']*')\s*\|\s*format\((.*)\)$""", re.S)
_PLACEHOLDER = re.compile(r"%[sd]")


def parse_questions(raw: str) -> list[dict]:
    doc = yaml.safe_load(raw) or {}
    return doc.get("questions") or []


def lookup(questions: list[dict], path: list[str]) -> tuple[Any, bool]:
    """Default at a dotted path, e.g. network.web_port.port_number."""
    qs = questions
    for i, part in enumerate(path):
        match = next((q for q in qs if q.get("variable") == part), None)
        if match is None:
            return None, False
        schema = match.get("schema") or {}
        if i == len(path) - 1:
            return schema.get("default"), True
        qs = schema.get("attrs") or []
    return None, False


def scalar(value: Any) -> tuple[str, bool]:
    """Format a YAML scalar the way the TrueNAS library writes environment values."""
    if isinstance(value, bool):
        return ("true" if value else "false"), True
    if isinstance(value, (str, int)):
        return str(value), True
    if isinstance(value, float):
        return (str(int(value)) if value.is_integer() else repr(value)), True
    return "", False


@dataclass
class Sources:
    questions: list[dict]
    consts: dict[str, Any] = field(default_factory=dict)
    uid: int = 568
    gid: int = 568

    def resolve(self, expr: str) -> tuple[str, bool]:
        expr = expr.strip()
        if m := _FORMAT.match(expr):
            return self._format(m.group(1)[1:-1], m.group(2))
        if len(expr) >= 2 and expr[0] == expr[-1] and expr[0] in "\"'":
            inner = expr[1:-1]
            return inner, not any(c in inner for c in "\"'{}")
        if re.fullmatch(r"-?\d+", expr):
            return expr, True
        if not expr.startswith("values.") or _UNSAFE_REF.search(expr):
            return "", False
        path = expr[len("values."):].split(".")
        if path[0] == "consts" and len(path) == 2:
            return scalar(self.consts.get(path[1]))
        if expr == "values.run_as.user":
            return str(self.uid), True
        if expr == "values.run_as.group":
            return str(self.gid), True
        value, ok = lookup(self.questions, path)
        return scalar(value) if ok else ("", False)

    def _format(self, fmt: str, raw_args: str) -> tuple[str, bool]:
        """Jinja's "fmt"|format(a, b) with %s and %d placeholders only."""
        values = []
        for arg in split_args(raw_args):
            value, ok = self.resolve(arg)
            if not ok:
                return "", False
            values.append(value)
        if len(_PLACEHOLDER.findall(fmt)) != len(values) or any(c in fmt for c in "\"'{}"):
            return "", False
        parts = iter(values)
        return _PLACEHOLDER.sub(lambda _: next(parts), fmt), True

    def list(self, expr: str) -> tuple[list[str], bool]:
        """A list literal such as ["--port", values.network.web_port.port_number]."""
        expr = expr.strip()
        if len(expr) < 2 or expr[0] != "[" or expr[-1] != "]":
            return [], False
        out = []
        for item in split_args(expr[1:-1]):
            value, ok = self.resolve(item)
            if not ok:
                return [], False
            out.append(value)
        return out, True


def split_args(text: str) -> list[str]:
    """Split on top-level commas, keeping quoted strings and brackets whole."""
    out, depth, start, quote = [], 0, 0, ""
    for i, c in enumerate(text):
        if quote:
            if c == quote:
                quote = ""
        elif c in "\"'":
            quote = c
        elif c in "([{":
            depth += 1
        elif c in ")]}":
            depth -= 1
        elif c == "," and depth == 0:
            out.append(text[start:i].strip())
            start = i + 1
    rest = text[start:].strip()
    if rest:
        out.append(rest)
    return out
