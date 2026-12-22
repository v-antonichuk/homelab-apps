# 0002 - Generated charts from the TrueNAS apps catalog

## Context
The TrueNAS catalog (`truenas/apps`, LGPL-3.0) lists about 600 apps as Jinja compose templates. ADR 0001
expects generated charts in `catalog/generated/`. bedrock-console already translates these templates for
its store (bedrock ADR 0011), with rules for what cannot run under Pod Security baseline.

## Decision
`tools/truenas/` ports bedrock-console's translator to Python and writes one thin chart per translatable
app (stable and community trains) on the `common` library, tier `generated`, version = TrueNAS app
version. Apps needing several containers or `tpl.deps` services (Postgres, Redis), host access, devices,
the Docker socket, capabilities beyond baseline, or unreadable commands are listed in
`docs/catalog/truenas.md` with the reason but not generated. Optional features inside `{% if %}` are
skipped unless every enclosing condition is on by default; alternative images (GPU builds, Plex Pass)
do not block. Curated names win: no generated chart shadows `charts/apps/`. Generated apps
start with ingress off; settings TrueNAS fills from user input are listed as comments in `values.yaml`.
`scripts/vendor-common.sh` replaces per-chart `helm dependency build` (seconds each) in lint and release.

## Consequences
About 300 more charts in CI and releases; lint takes minutes, release publishes only new versions. Rules
that differ from bedrock-console: port = `web_port`, else one outside `{% if %}`, never HTTPS; blocking
features on by default count; only extra containers block, not alternative images.
Charts are unverified until someone deploys them; regenerate rather than edit, override per cluster.
