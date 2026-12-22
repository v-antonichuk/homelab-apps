#!/usr/bin/env bash
# Package the common library once and copy it into every app chart's charts/ folder.
# Same result as `helm dependency build` per chart, which takes seconds each (300+ charts).
#   scripts/vendor-common.sh [chart-dir...]    (default: charts/apps/* and catalog/generated/*)
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
helm package charts/library/common -d "$tmp" >/dev/null
pkg=$(ls "$tmp"/common-*.tgz)
want=$(basename "$pkg" .tgz)
want=${want#common-}

if [[ $# -gt 0 ]]; then charts=("$@"); else charts=(charts/apps/*/ catalog/generated/*/); fi
n=0
for chart in "${charts[@]}"; do
  [[ -f "$chart/Chart.yaml" ]] || continue
  dep=$(awk '/- name: common/{f=1;next} f&&/version:/{print $2; exit}' "$chart/Chart.yaml")
  [[ $dep == "$want" ]] || { echo "$chart needs common $dep, library is $want" >&2; exit 1; }
  rm -rf "$chart/charts"
  mkdir -p "$chart/charts"
  cp "$pkg" "$chart/charts/"
  n=$((n + 1))
done
echo "common $want copied into $n chart(s)"
