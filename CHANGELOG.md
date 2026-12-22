# Changelog

## [Unreleased]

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
