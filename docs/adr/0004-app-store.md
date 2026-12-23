# 0004 - App Store through Portainer

## Context
The 300+ charts install only with the Helm CLI or Portainer's raw values editor, where the user has to know
each app's keys. TrueNAS asks per-app questions in a form instead. The cluster already runs Portainer,
which manages the Helm releases and has per-user accounts and access rules.

## Decision
A server-rendered Go app (`store/`, chart `app-store`) reads the published `index.yaml` and chart packages,
builds the form from the chart's values, schema and the TrueNAS questions, and installs, upgrades and
uninstalls through Portainer's Helm API with the signed-in user's Portainer token. It holds no admin
credential. The questions are exported by the generator to `catalog/questions.json` and published beside
`index.yaml` instead of inside the charts, because published chart versions are immutable and follow the
TrueNAS app version. Only releases whose chart came from this repo can be changed from the store.

## Consequences
Portainer must be reachable and running; its access rules decide what each user can do. Answers to private
questions land as plain env values in the release (Secret-backed env needs a `common` change). Sessions are
in memory, so a restart signs everyone out and only one replica is supported. The image
`ghcr.io/<owner>/homelab-store` is built on every `v*` tag.
