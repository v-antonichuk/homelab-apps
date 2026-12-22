#!/usr/bin/env bash
# Sparse, shallow clone of truenas/apps (LGPL-3.0): catalog.json plus the files generate.py reads.
#   tools/truenas/fetch.sh <dir>
set -euo pipefail
[[ $# -eq 1 ]] || { echo "usage: $0 <dir>" >&2; exit 2; }
DIR=$1
[[ -e $DIR ]] && { echo "$DIR exists; pass a new directory" >&2; exit 1; }

git clone -q --depth 1 --filter=blob:none --sparse https://github.com/truenas/apps.git "$DIR"
patterns=()
for train in stable community; do
  for file in app.yaml ix_values.yaml questions.yaml templates/docker-compose.yaml; do
    patterns+=("/ix-dev/$train/*/$file")
  done
done
git -C "$DIR" sparse-checkout set --no-cone /catalog.json "${patterns[@]}"
echo "truenas/apps $(git -C "$DIR" rev-parse --short HEAD) in $DIR"
