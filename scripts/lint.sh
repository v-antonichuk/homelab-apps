#!/usr/bin/env bash
# Lint and render every chart (same checks as CI).
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

python3 tools/sync.py --check
python3 -P -m unittest discover -s tools/truenas -q
yamllint -s .
helm lint charts/library/common
scripts/vendor-common.sh

fail=0
for chart in charts/apps/*/ catalog/generated/*/; do
  [[ -f "$chart/Chart.yaml" ]] || continue
  name=$(basename "$chart")
  if ! helm lint "$chart" -f clusters/homelab/global.yaml >/dev/null; then
    echo "LINT FAIL $name"; helm lint "$chart" -f clusters/homelab/global.yaml; fail=1; continue
  fi
  if ! out=$(helm template "$name" "$chart" -n media -f clusters/homelab/global.yaml); then
    echo "RENDER FAIL $name"; fail=1; continue
  fi
  if command -v kubeconform >/dev/null; then
    kubeconform -strict -summary -ignore-missing-schemas <<<"$out" >/dev/null \
      || { echo "SCHEMA FAIL $name"; fail=1; continue; }
  else
    echo "warn: kubeconform not installed, skipped manifest schema check" >&2
  fi
  echo "ok $name"
done
exit $fail
