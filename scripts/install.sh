#!/usr/bin/env bash
# Install or upgrade one app from this repo onto a cluster.
#   scripts/install.sh <app> [namespace]        (default namespace: media)
#   CLUSTER=homelab scripts/install.sh radarr
# Values: chart defaults < clusters/$CLUSTER/global.yaml < clusters/$CLUSTER/<app>.yaml
set -euo pipefail

usage() { echo "usage: $0 <app> [namespace]" >&2; exit 2; }
[[ $# -ge 1 ]] || usage
APP=$1
NS=${2:-media}
CLUSTER=${CLUSTER:-homelab}
ROOT=$(cd "$(dirname "$0")/.." && pwd)

CHART=""
for dir in "$ROOT/charts/apps/$APP" "$ROOT/catalog/generated/$APP"; do
  [[ -f "$dir/Chart.yaml" ]] && CHART=$dir && break
done
[[ -n "$CHART" ]] || { echo "no chart named '$APP'" >&2; exit 1; }

VALUES=(-f "$ROOT/clusters/$CLUSTER/global.yaml")
[[ -f "$ROOT/clusters/$CLUSTER/$APP.yaml" ]] && VALUES+=(-f "$ROOT/clusters/$CLUSTER/$APP.yaml")

"$ROOT/scripts/vendor-common.sh" "$CHART" >/dev/null
helm upgrade --install "$APP" "$CHART" -n "$NS" "${VALUES[@]}" --wait --timeout 10m
