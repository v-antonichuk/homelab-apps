#!/usr/bin/env python3
"""Regenerate the shared files of every app chart.

For each charts/apps/<app>/ (and catalog/generated/<app>/):
  - values.schema.json  <- tools/schema/base.schema.json (+ title)
  - templates/app.yaml  <- one include of the common library

Run after changing the base schema or adding an app. CI runs it with
--check and fails if any file is out of date.
"""
import argparse
import json
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
BASE = ROOT / "tools" / "schema" / "base.schema.json"
CHART_DIRS = [ROOT / "charts" / "apps", ROOT / "catalog" / "generated"]
TEMPLATE = '{{ include "common.all" . }}\n'


def expected_files(chart: pathlib.Path) -> dict[pathlib.Path, str]:
    schema = json.loads(BASE.read_text())
    schema["title"] = chart.name
    return {
        chart / "values.schema.json": json.dumps(schema, indent=2) + "\n",
        chart / "templates" / "app.yaml": TEMPLATE,
    }


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="fail instead of writing")
    args = parser.parse_args()

    stale = []
    for parent in CHART_DIRS:
        if not parent.is_dir():
            continue
        for chart in sorted(p for p in parent.iterdir() if (p / "Chart.yaml").is_file()):
            for path, content in expected_files(chart).items():
                if path.is_file() and path.read_text() == content:
                    continue
                stale.append(path.relative_to(ROOT))
                if not args.check:
                    path.parent.mkdir(parents=True, exist_ok=True)
                    path.write_text(content)

    for path in stale:
        print(("STALE " if args.check else "wrote ") + str(path))
    return 1 if (args.check and stale) else 0


if __name__ == "__main__":
    sys.exit(main())
