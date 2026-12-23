# App Store

A small web app that installs the charts of this repository through Portainer, with an install form
like TrueNAS's. It has no database and no credentials of its own: you sign in with your Portainer
account, and every install, change and removal is a Portainer API call made as you.

## What it does

| Page | |
|---|---|
| Apps | every chart in the Helm repo, grouped by category, with search; icon, description, version |
| App | details and *Install*: release name, namespace and the form |
| Installed | the Helm releases Portainer manages; *Configure* and *Uninstall* for those from this repo |
| Configure | the same form filled with the release's current values, and the chart version to run |
| Uninstall | removes the release after you type its name; volumes are kept (`helm.sh/resource-policy: keep`) |

The form has:

- the TrueNAS questions for generated apps (`questions.json`, published next to `index.yaml`),
  grouped as in TrueNAS, with their limits, choices and required fields;
- *Web access*: publish at `https://<name>.<domain>` (Ingress), optionally another host;
- *Storage*: size of each volume; *Resources*: memory and CPU limits;
- *Advanced*: image tag and extra environment variables.

Installs start from `STORE_BASE_VALUES` (the cluster's `global.yaml`) and the form changes only the
fields it shows, so values set elsewhere (in Portainer's editor, say) survive *Configure*.
An install never replaces an existing release with the same name and namespace.

## Namespaces

Each app goes to its category's namespace by default, created on its first install:

| Namespace | Categories |
|---|---|
| `media` | Media, Media Management, Media Servers, Downloaders |
| `productivity` | Productivity, Financial, Health, Utilities |
| `network` | Networking |
| `storage` | Storage, Backup |
| `security` | Security, Authentication |
| `games` | Games |
| `observability` | Monitoring (the cluster's own `monitoring` is left alone) |
| `ai` | Ai |
| `home` | Home Automation |
| `tools` | Management, Database, Development |

The form offers the existing namespaces that `STORE_NAMESPACES` or this table allows, plus the app's own
category namespace marked *(new)* when it doesn't exist yet. Only that one can be created, as you through
Portainer, so its rights apply; a system namespace, `default` and `kube-*` never are. New namespaces get the
cluster's default pod security (`baseline` on Talos). Uninstalling never removes a namespace, because the
app's volumes stay in it.

## Settings

All by environment variable; the chart's `values.yaml` sets the first three.

| Variable | Default | |
|---|---|---|
| `STORE_REPO_URL` | — | Helm repo (https) with `index.yaml` and `questions.json` |
| `STORE_PORTAINER_URL` | — | Portainer API (https), e.g. `https://portainer.portainer.svc:9443` |
| `STORE_PORTAINER_ENDPOINT` | `1` | Portainer environment id of this cluster |
| `STORE_PORTAINER_CA_PEM` / `_CA_FILE` | system roots | CA that signed Portainer's certificate |
| `STORE_PORTAINER_SERVER_NAME` | URL host | name in Portainer's certificate, when the URL uses another |
| `STORE_BASE_VALUES` / `_FILE` | empty | YAML every install starts from |
| `STORE_NAMESPACES` | all non-system | existing namespaces offered for installs (comma-separated) |
| `STORE_CATEGORY_NAMESPACES` | the table above | `Category=namespace,…` replaces the table; `off` creates none |
| `STORE_TRUSTED_PROXIES` | none | CIDRs whose `X-Forwarded-For` is believed (for the login lockout) |
| `STORE_ICON_HOSTS` | `media.sys.truenas.net` | hosts app icons may be fetched from |
| `STORE_LISTEN` | `:8080` | listen address |

The homelab values are in `clusters/homelab/app-store.yaml`.

## Security

- Sessions live in memory (8 h, lost on restart); the Portainer token never reaches the browser.
  The cookie is `Secure`, `HttpOnly`, `SameSite=Strict`; every form carries a CSRF token.
- 5 failed sign-ins lock out the address and, separately, the username (case-folded) for 15 minutes; attempts are
  counted before Portainer is asked, so parallel guesses can't exceed the limit.
- No JavaScript; the CSP allows only the app's own stylesheet and images.
- Portainer is reached over TLS 1.3 and its certificate is verified.
- Icons are fetched server-side only from `STORE_ICON_HOSTS`, images only, at most 512 KiB.
- Only releases whose chart came from `STORE_REPO_URL` can be changed here.

## Limits

- Answers to private questions (passwords) are stored as plain environment variables in the Helm
  release, readable by anyone who can read the release in Portainer or the namespace's Secrets.
- Generated apps are unverified conversions; check the notes at the top of their `values.yaml`.
- Volumes left after an uninstall have to be deleted in Portainer (*Volumes*).

## Development

```bash
cd store
go test -race ./...
go run ./cmd/store            # with the STORE_* variables set
docker build -t homelab-store --build-arg VERSION=dev .
```

Tests use recorded Portainer responses and real charts in `internal/*/testdata`.
