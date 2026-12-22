# 0001 - Chart architecture: one library chart, thin app charts, schema as UI contract

## Context
The catalog must cover a few hand-tuned apps and, later, hundreds generated from the Unraid
community feed, and an App Store UI must offer install forms for all of them. Per-app templates
would not scale, and a UI tied to each chart's quirks would never be finished.

## Decision
All apps use the `common` library chart and share one values shape (image, env, service.ports,
ingress, persistence, resources). Catalog metadata lives in `Chart.yaml` (`icon`, `description`,
`homelab-apps/*` annotations). One base `values.schema.json` with `x-ui` hints is copied into every
chart by `tools/sync.py`; Helm validates against it and the App Store renders forms from it.
Cluster-specific settings live in `clusters/<cluster>/`, never in charts. Images are pinned.

## Consequences
New apps are two small files. Library changes affect every app, so `scripts/lint.sh` renders all
charts in CI. Apps needing more than the shared shape use `initContainers`, extra `persistence`
entries, or a dedicated template added next to `templates/app.yaml`.
