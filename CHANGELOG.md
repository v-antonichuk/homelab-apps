# Changelog

## [v0.8.0] - 23 Dec 2026

### Added
- App Store: each app goes to its category's namespace by default (`media`, `productivity`, `network`, …),
  created through Portainer on its first install; `STORE_CATEGORY_NAMESPACES` changes the table (ADR 0005).
  Chart `app-store` 0.1.6.

## [v0.7.9] - 23 Dec 2026

### Changed
- TROUBLESHOOTING: a Service gets no OPNsense record when annotated with the `external-dns.alpha.` prefix,
  which external-dns v0.24 ignores.

## [v0.7.8] - 23 Dec 2026

### Added
- external-dns also reads nodes: each node's name under avpit.net gets an OPNsense record for its InternalIP
  (`talos.avpit.net` -> 192.168.0.114).

## [v0.7.7] - 23 Dec 2026

### Added
- external-dns also reads Services: one annotated `external-dns.kubernetes.io/hostname` gets an OPNsense
  record (Omni's LoadBalancer, `omni.avpit.net`). The `external-dns.alpha.` prefix is ignored by v0.24.

## [v0.7.6] - 23 Dec 2026

### Changed
- TROUBLESHOOTING: lost Helm release records were a bulk Portainer removal of "unused" Secrets and ConfigMaps;
  how to find such deletions in the audit log and restore the releases.

## [v0.7.5] - 23 Dec 2026

### Security
- App Store sign-in limiter: the evicted count is kept as a per-table floor for one lockout period, so a key
  coming back through a slot freed by expiry (not eviction) doesn't restart from zero. Chart `app-store` 0.1.5.

## [v0.7.4] - 23 Dec 2026

### Security
- App Store sign-in limiter: a key entering a full table inherits the evicted record's count (Space-Saving),
  so a username pushed out by a flood of new ones is never counted lower than its real failures. Chart
  `app-store` 0.1.4.

## [v0.7.3] - 23 Dec 2026

### Security
- App Store sign-in limiter: separate bounded tables for addresses and usernames; a full table evicts the
  unlocked record with the fewest failures, never the current attempt's, until each new key fits (0.7.2 could
  grow past its cap and let address churn reset a username's lockout). Chart `app-store` 0.1.3.

## [v0.7.2] - 23 Dec 2026

### Security
- App Store sign-in: usernames are case-folded like `strings.EqualFold` for the lockout key (`ſam` = `sam`);
  a full limiter table evicts the oldest unlocked record instead of refusing every sign-in.

### Fixed
- App Store: uninstall showed the install message ("until it runs"); chart `app-store` 0.1.2.

## [v0.7.1] - 22 Dec 2026

### Security
- App Store sign-in: attempts are reserved before Portainer is asked (parallel guesses could pass the limit),
  and failures are also limited per username, so a forged `X-Forwarded-For` can't reset the lockout.

### Fixed
- Store test chart packages were excluded by `*.tgz` in `.gitignore`; CI tests failed.
- Release retries the App Store image push when a new GHCR package refuses the first tag.

## [v0.7.0] - 22 Dec 2026

### Added
- App Store (`store/`, chart `app-store`): browse the catalog, install with a TrueNAS-style form, configure,
  upgrade and uninstall through Portainer as the signed-in Portainer user (ADR 0004).
- `catalog/questions.json`: TrueNAS install questions (150 apps), published to the Helm repo as `questions.json`.
- CI: Go vet and tests for `store/`; release builds `ghcr.io/<owner>/homelab-store:<version>`.

### Changed
- TROUBLESHOOTING: apps running but missing from Portainer and `helm list` (lost release records).

## [v0.6.0] - 22 Dec 2026

### Added
- `infra/external-dns/`: OPNsense Unbound host overrides for every Ingress, removed with the Ingress (ADR 0003).
- `infra/cert-manager/`: Let's Encrypt wildcard `*.avpit.net` as Traefik's default certificate (DNS-01 via Cloudflare).

## [v0.5.0] - 22 Dec 2026

### Changed
- `docs/catalog/truenas.md` grouped by category, with a per-category count of deployable apps.

## [v0.4.0] - 22 Dec 2026

### Added
- 309 generated charts from the TrueNAS apps catalog (`catalog/generated/`, unverified) and the full app
  list with deploy status (`docs/catalog/truenas.md`); generator in `tools/truenas/` (ADR 0002).
- `common` 0.2.0: `command` (replaces the image entrypoint).
- `scripts/vendor-common.sh`: package `common` once instead of `helm dependency build` per chart.

### Fixed
- `common`: `checksum/values` annotation quoted; a hash that looked like a number failed validation.

## [v0.3.0] - 22 Dec 2026

### Fixed
- `common` 0.1.1: `volumes`/`volumeMounts` omitted when empty (server-side apply read the empty keys as removals);
  FlareSolverr chart 0.1.1. Other charts render unchanged.
- Release workflow skips chart versions already in GHCR, so a published version is never overwritten.

### Changed
- TROUBLESHOOTING: handing CLI-installed releases over to Portainer (field-manager conflicts).

## [v0.2.1] - 22 Dec 2026

### Fixed
- Release workflow retries `helm push` when GHCR returns 404 on the tag step (Helm 4 read-after-write race).

## [v0.2.0] - 22 Dec 2026

### Added
- Release workflow publishes a classic Helm repo (`index.yaml`) to GitHub Pages, for Portainer and
  `helm repo add`, alongside the GHCR OCI push.

### Security
- Bazarr and SABnzbd charts (0.2.0): ingress off by default, since both start without a login.

## [v0.1.0] - 22 Dec 2026

### Added
- `common` library chart: Deployment, Service, Ingress, PVCs, probes, hardening defaults.
- Base values schema with `x-ui` hints for the App Store; `tools/sync.py` keeps charts in step.
- Curated charts: Prowlarr, Radarr, Sonarr, Lidarr, Bazarr, FlareSolverr, Seerr, Jellyfin,
  qBittorrent, SABnzbd.
- `clusters/homelab` settings, `scripts/install.sh`, `scripts/lint.sh`, CI lint and release workflows.
