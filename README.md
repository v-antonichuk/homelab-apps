# homelab-apps

Helm charts for self-hosted apps on a home Kubernetes cluster — an app catalog in the spirit of
Unraid Community Apps and TrueNAS Apps, built on plain Helm.

- **Curated apps** (`charts/apps/`) are hand-tuned and tested: the *arr media stack, Jellyfin,
  download clients.
- **Generated apps** (`catalog/generated/`) are converted automatically from the
  [TrueNAS apps catalog](https://github.com/truenas/apps) and marked *unverified* until reviewed. The
  full list, including apps that cannot run here and why: [docs/catalog/truenas.md](docs/catalog/truenas.md).
- **App Store** (`store/`) lists every chart with its icon and description and installs, configures
  and removes apps through Portainer with a TrueNAS-style form (ADR 0004).

## How it fits together

```
charts/library/common/     shared templates: Deployment, Service, Ingress, PVCs
charts/apps/<app>/         Chart.yaml (catalog metadata) + values.yaml (app defaults)
clusters/<cluster>/        per-cluster settings: domain, timezone, storage class, overrides
tools/schema/              base values schema (the contract the App Store renders)
tools/sync.py              regenerates each chart's schema and template from the base
tools/truenas/             TrueNAS catalog -> catalog/generated/<app> charts + docs/catalog/truenas.md
catalog/generated/<app>/   generated charts (do not edit; regenerate)
scripts/                   install, lint and vendor-common helpers
store/                     App Store web app (Go); chart in charts/apps/app-store/
```

Every app chart is small: it declares its image, ports, volumes and probes, and the `common`
library does the rest. Values are merged in this order:

1. library defaults (`charts/library/common/templates/_defaults.tpl`)
2. the app's `values.yaml`
3. `clusters/<cluster>/global.yaml`
4. `clusters/<cluster>/<app>.yaml` (optional per-app overrides)

## Requirements on the cluster

| What | Why |
|---|---|
| An ingress controller with a default TLS certificate (Traefik here) | apps are published at `https://<app>.<domain>` |
| A default storage class for app settings (`fast` here) | each app keeps its config on its own PVC |
| A PVC named `media-data` in the app namespace | shared `/data` folder for media apps (see below) |

### Media layout

Media apps share one volume mounted at `/data`, following the
[TRaSH guides](https://trash-guides.info/File-and-Folder-Structure/):

```
/data/torrents/{movies,tv,music}     qBittorrent downloads
/data/usenet/{incomplete,complete/…} SABnzbd downloads
/data/media/{movies,tv,music}        library (Radarr/Sonarr/Lidarr import, Jellyfin reads)
```

Because downloads and library are on the same filesystem, imports are instant hardlinks.

## Usage

```bash
scripts/install.sh radarr              # install/upgrade into namespace "media"
CLUSTER=homelab scripts/install.sh jellyfin media
helm uninstall radarr -n media         # app settings PVC is kept (helm.sh/resource-policy: keep)
scripts/lint.sh                        # what CI runs
```

## Installing from the published repo (Portainer, plain Helm)

Each `vX.Y.Z` tag publishes every chart to two places:

| Where | URL |
|---|---|
| Classic Helm repo (GitHub Pages) | `https://<owner>.github.io/homelab-apps` |
| OCI registry (GHCR) | `oci://ghcr.io/<owner>/homelab-apps/<chart>` |

```bash
helm repo add homelab-apps https://<owner>.github.io/homelab-apps
helm install radarr homelab-apps/radarr -n media -f clusters/homelab/global.yaml
```

**Portainer** (Kubernetes environment): *Settings → Helm repositories*, add
`https://<owner>.github.io/homelab-apps`, then install apps from *Helm* in the environment.
Portainer only shows the chart's own `values.yaml`, so paste the `global:` block from
`clusters/<cluster>/global.yaml` (and any per-app overrides) into the values editor.

One-time setup after the first release has created the `gh-pages` branch:

```bash
gh api repos/<owner>/homelab-apps/pages -X POST -f 'source[branch]=gh-pages' -f 'source[path]=/'
```

The repository must be public for GitHub Pages on a free plan, and the GHCR packages must be made
public for anonymous `helm pull`.

## Securing web access

Bazarr and SABnzbd start without a login, so their ingress is off by default. To publish one,
set a username and password in the app first (port-forward:
`kubectl -n media port-forward deploy/bazarr 6767`), then install with
`--set ingress.enabled=true`. Or put an auth middleware in front of any app with
`ingress.annotations`, e.g. Traefik:
`traefik.ingress.kubernetes.io/router.middlewares: <namespace>-<middleware>@kubernetescrd`.

Jellyfin and Seerr give admin rights to whoever completes their setup wizard first: finish it
right after installing.

## Cluster add-ons: DNS names and certificates

`infra/` holds the values for two add-ons installed once per cluster (via Portainer → Helm):

| Add-on | What it does | Files |
|---|---|---|
| external-dns + OPNsense webhook | creates an Unbound host override (plus a TXT ownership record) for every Ingress under `avpit.net`, and removes it when the Ingress is deleted | `infra/external-dns/` |
| cert-manager + Let's Encrypt | keeps a wildcard `*.avpit.net` certificate in `traefik/traefik-default-tls`, Traefik's default, so every Ingress gets a trusted certificate without per-app settings | `infra/cert-manager/` |

Secrets are created by hand and never committed: `external-dns/external-dns-opnsense-secret`
(OPNsense API key, user in a group with the `Services: Unbound` privilege) and
`cert-manager/cloudflare-api-token` (Cloudflare token: Zone DNS Write + Zone Read on `avpit.net` only).
Apply `infra/cert-manager/issuers.yaml` and `certificate.yaml` with `kubectl apply` after installing cert-manager.
See ADR 0003.

## App Store

`https://app-store.<domain>`: sign in with your Portainer account, pick an app, fill in the form
(the TrueNAS questions for generated apps, plus web access, storage, resources and image tag) and
install. *Installed* lists the releases in Portainer; those installed from this repo can be
reconfigured, upgraded and uninstalled there (volumes are kept). Every action runs as your Portainer
user, so Portainer's access rules apply and its activity log shows who did what. Each app goes to
its category's namespace (`media`, `productivity`, `network`, …), created on its first install.

```bash
kubectl create namespace app-store
kubectl label namespace app-store pod-security.kubernetes.io/enforce=restricted
helm install app-store homelab-apps/app-store -n app-store \
  -f clusters/homelab/global.yaml -f clusters/homelab/app-store.yaml
```

Settings and limits: [store/README.md](store/README.md).

## TrueNAS apps (generated)

[docs/catalog/truenas.md](docs/catalog/truenas.md) lists every TrueNAS app with whether it can be
deployed here. Generated ones install like any other chart, e.g. `scripts/install.sh it-tools tools`
or from Portainer → Helm. They start with ingress off and use TrueNAS defaults (run as `568:568`,
5Gi volumes); check the comments at the top of the chart's `values.yaml` for settings to fill in, and
put overrides in `clusters/<cluster>/<app>.yaml`.

Regenerate from the current catalog:

```bash
tools/truenas/fetch.sh /tmp/truenas-apps
python3 -P tools/truenas/generate.py /tmp/truenas-apps
python3 tools/sync.py && scripts/lint.sh
```

## Adding an app

1. Create `charts/apps/<app>/Chart.yaml` and `values.yaml` (copy a similar app).
2. Fill in the catalog annotations: `homelab-apps/display-name`, `homelab-apps/category`,
   `homelab-apps/tier`, plus `icon`, `home`, `description`.
3. Pin the image tag — never `latest`.
4. Run `tools/sync.py`, then `scripts/lint.sh`.

## Apps

| App | Category | Web | Notes |
|---|---|---|---|
| Prowlarr | Media Management | yes | indexers; add FlareSolverr as a proxy |
| Radarr / Sonarr / Lidarr | Media Management | yes | movies / TV / music |
| Bazarr | Media Management | opt-in | subtitles; no login by default, so ingress is off |
| FlareSolverr | Media Management | no | internal: `http://flaresolverr:8191` |
| Seerr | Media Management | yes | requests |
| Jellyfin | Media Servers | yes | reads `/data` read-only |
| qBittorrent | Downloaders | yes | temporary password in the pod log on first start |
| SABnzbd | Downloaders | opt-in | no login by default, so ingress is off; host is whitelisted automatically |

See [TROUBLESHOOTING.md](TROUBLESHOOTING.md) and [docs/adr/](docs/adr/).
