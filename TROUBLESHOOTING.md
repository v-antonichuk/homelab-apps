# Troubleshooting

## Problem: chart changes to `common` have no effect
**Symptom**: edits in `charts/library/common/` don't show up in `helm template` output.
**Cause**: each app bundles a packaged copy of the library in `charts/apps/<app>/charts/`.
**Fix**: `scripts/vendor-common.sh charts/apps/<app>` (`scripts/install.sh`, `scripts/lint.sh` and the release do this).

## Problem: SABnzbd shows "Access denied - Hostname verification failed"
**Symptom**: the web UI refuses `https://sabnzbd.<domain>`.
**Cause**: SABnzbd only accepts host names listed in `host_whitelist`.
**Fix**: the chart's init container adds the ingress host on every start; restart the pod
(`kubectl -n media rollout restart deploy/sabnzbd`). A custom `ingress.host` is picked up too.

## Problem: qBittorrent login fails on first start
**Symptom**: `admin` / `adminadmin` is rejected.
**Cause**: current qBittorrent generates a temporary password on first start.
**Fix**: `kubectl -n media logs deploy/qbittorrent | grep -i password`, log in, set your own.

## Problem: pod stuck in Pending with "unbound immediate PersistentVolumeClaims"
**Symptom**: media apps don't start; `kubectl describe pod` mentions `media-data`.
**Cause**: the shared `media-data` PVC doesn't exist in that namespace.
**Fix**: create it first (cluster-specific; see README "Requirements on the cluster").

## Problem: `helm lint` fails with "values don't meet the specifications of the schema"
**Symptom**: install or lint fails naming a values path.
**Cause**: `values.schema.json` rejects the value (e.g. `size: 10G` instead of `10Gi`).
**Fix**: correct the value; the error names the exact path and the expected pattern.

## Problem: Portainer or `helm repo add` gets 404 for the Helm repo
**Symptom**: `https://<owner>.github.io/homelab-apps/index.yaml` returns 404 after a release.
**Cause**: GitHub Pages isn't enabled for the `gh-pages` branch (the release only pushes the branch).
**Fix**: `gh api repos/<owner>/homelab-apps/pages -X POST -f 'source[branch]=gh-pages' -f 'source[path]=/'`;
on a private repo, Pages needs a paid plan.

## Problem: a chart change doesn't appear in the published Helm repo
**Symptom**: after a new tag, Portainer still installs the old chart contents.
**Cause**: a published chart version is immutable on gh-pages; an unchanged `version:` keeps the old package.
**Fix**: bump `version` in the chart's `Chart.yaml`, then tag a new release.

## Problem: Bazarr or SABnzbd has no `https://<app>.<domain>` address
**Symptom**: the host returns 404 after installing; no Ingress exists for the app.
**Cause**: since chart 0.2.0 their ingress is off by default, because both start without a login.
**Fix**: set a login via `kubectl -n media port-forward deploy/<app> <port>`, then reinstall with
`--set ingress.enabled=true` (or `ingress.enabled: true` in `clusters/<cluster>/<app>.yaml`).

## Problem: release fails with `failed to perform "Tag" on destination: sha256:…: not found`
**Symptom**: "Push charts to GHCR" fails after `Login Succeeded`; the manifest shows up untagged in GHCR.
**Cause**: GHCR sometimes 404s the read-back of a manifest it just accepted; Helm 4 doesn't retry 404s.
**Fix**: the workflow retries that error up to 5 times. If it still fails, re-run the job (`gh run rerun <id>`).

## Problem: Portainer upgrade of a CLI-installed release fails with "Apply failed with N conflicts: conflict with \"helm\""
**Symptom**: Portainer → Helm upgrade returns 500; the release is marked `failed`; the app keeps running the old version.
**Cause**: Helm 4 CLI (`scripts/install.sh`) applies server-side as field manager `helm`; Portainer applies as `portainer`
without forcing conflicts. Version upgrades conflict on labels and checksums; even the same version conflicts when
the chart renders an empty field (FlareSolverr chart 0.1.0 `volumes:`, fixed in 0.1.1), since an empty value in
an apply means "remove".
**Fix**: hand the objects to Portainer, run the upgrade in Portainer, then drop the CLI's entries (emptying
`managedFields` does not work: the API server then reports `before-first-apply` conflicts):
1. `helm template <app> homelab-apps/<app> --version <ver> -n media -f clusters/<cluster>/global.yaml | kubectl -n media apply --server-side --field-manager=portainer --force-conflicts -f -`
   (`<ver>` = the running version for a plain handover, which restarts nothing; omit objects a new version removes)
2. Portainer → Helm → upgrade `<app>` (same chart, version and values).
3. Remove the `manager: helm` entries: `kubectl -n media get <obj> --show-managed-fields -o json`, then
   `kubectl -n media patch <obj> --type=json -p '[{"op":"remove","path":"/metadata/managedFields/<index>"}]'`.

## Problem: a generated TrueNAS app starts but doesn't work
**Symptom**: the pod runs, but the app errors out, asks for missing settings, or can't write its files.
**Cause**: generated charts are unverified; settings TrueNAS fills from user input aren't carried over, and
they run as TrueNAS's `568:568` with 5Gi volumes.
**Fix**: read the comments at the top of `catalog/generated/<app>/values.yaml`; set env, `podSecurityContext`
or `persistence.<name>.size` in `clusters/<cluster>/<app>.yaml`, then reinstall.

## Problem: kubeconform "checksum/values: got number, want null or string"
**Symptom**: lint fails for one chart after a values change.
**Cause**: `common` < 0.2.0 left the hash unquoted; some hashes parse as numbers.
**Fix**: `common` 0.2.0 quotes it; rebuild the chart's `charts/` with `scripts/vendor-common.sh`.

## Problem: external-dns pod in CrashLoopBackOff with "service/status was not successful: 403"
**Symptom**: the `webhook` container exits; `external-dns` logs "connection refused localhost:8888".
**Cause**: the OPNsense API user lacks `Services: Unbound`; `Unbound DNS: General` and `Edit Host and Domain
Override` don't cover `api/unbound/service/*`.
**Fix**: add `Services: Unbound` to the user's group, then `kubectl -n external-dns rollout restart deploy/external-dns-opnsense`.

## Problem: external-dns webhook fails with "x509: certificate signed by unknown authority" or a name mismatch
**Symptom**: webhook exits on start after OPNsense changed its web certificate.
**Cause**: the webhook trusts only `infra/external-dns/opnsense-ca.pem` (OPNsense's self-signed cert, `OPNsense.internal`, expires Sep 2027).
**Fix**: `openssl s_client -connect 192.168.0.1:443 </dev/null | openssl x509 > infra/external-dns/opnsense-ca.pem`, then
`kubectl -n external-dns create configmap opnsense-ca --from-file=ca.pem=infra/external-dns/opnsense-ca.pem --dry-run=client -o yaml | kubectl apply -f -`
and restart the deployment. `hostAliases` names must be lowercase (Portainer upgrade returns 500 otherwise).

## Problem: hand-made OPNsense host overrides disappear
**Symptom**: overrides you added in OPNsense are deleted a minute later.
**Cause**: external-dns with `registry: noop` (the webhook README example) and `policy: sync` treats every record as its own.
**Fix**: keep `registry: txt` as in `infra/external-dns/values.yaml`; it only deletes records with a `homelab` TXT owner record.

## Problem: a LoadBalancer Service gets no OPNsense record
**Symptom**: the Service is annotated with a hostname, but `dig <name> @192.168.0.1` is empty and the logs say
"All records are already up to date".
**Cause**: external-dns v0.24 reads only the `external-dns.kubernetes.io/` prefix (`EnableLegacyAnnotationPrefix:false`
in its startup config); `external-dns.alpha.kubernetes.io/hostname` from older docs is ignored.
**Fix**: annotate `external-dns.kubernetes.io/hostname: <name>.avpit.net`; `service` must be in `sources`. On the Mac,
a name looked up before the record existed stays unresolvable until `sudo dscacheutil -flushcache; sudo killall -HUP mDNSResponder`.

## Problem: browser shows "TRAEFIK DEFAULT CERT" or the certificate expired
**Symptom**: `https://<app>.avpit.net` warns about the certificate.
**Cause**: secret `traefik/traefik-default-tls` is missing or stale; usually the Cloudflare token was revoked or expired.
**Fix**: `kubectl -n traefik describe certificate wildcard-avpit-net` and `kubectl -n traefik get challenges`; replace
`cert-manager/cloudflare-api-token` (key `api-token`) with a new token (Zone DNS Write + Zone Read on avpit.net).

## Problem: apps run but Portainer and `helm list` no longer show them
**Symptom**: Deployments, PVCs and Ingresses exist; Portainer → Helm lists nothing for the namespace;
no `sh.helm.release.v1.*` Secrets there.
**Cause**: the Helm release Secrets were deleted. On 22 Dec 2026 20:11–20:13 UTC a bulk *Remove* in Portainer's
ConfigMaps & Secrets view (user `admin`) deleted 42 Secrets and 45 ConfigMaps in every namespace: Portainer marks
them "unused" because no pod mounts them. Lost with them: Traefik's `traefik-default-tls`, the Grafana dashboard
ConfigMaps and Alertmanager config of kube-prometheus-stack. Find who deleted what in the API server audit log:
`talosctl -n <node> read /var/log/audit/kube/kube-apiserver.log | grep '"verb":"delete"' | grep '"resource":"secrets"'`
(older files beside it; about a day is kept), and Portainer's activity log (`GET /api/useractivity/logs`).
**Fix**: reinstall each release with the same name, chart version and values; Helm adopts the objects through
their `meta.helm.sh/release-*` annotations and recreates deleted ones; nothing restarts. Check first that only
those annotations differ: `helm template <app> homelab-apps/<app> --version <ver> -n <ns> -f clusters/<cluster>/global.yaml | kubectl -n <ns> diff --server-side --field-manager=portainer --force-conflicts -f -`
(add `--no-hooks`; hooks run on install anyway). "conflict with <manager>" on a field the diff doesn't change:
retry with `--force-conflicts`. Never bulk-remove "unused" Secrets or ConfigMaps in Portainer.
