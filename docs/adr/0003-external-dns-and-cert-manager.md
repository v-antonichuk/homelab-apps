# 0003 - DNS names and certificates for Ingresses

## Context
App Ingresses (`<app>.avpit.net` on Traefik 192.168.0.250) had no DNS records and were served with
Traefik's self-signed default certificate. Adding hosts and certificates by hand doesn't scale and leaves stale entries.

## Decision
external-dns 0.24 with the OPNsense webhook (crutonjohn v1.0.0) writes Unbound host overrides, `policy: sync` with
`registry: txt` (owner `homelab`) so only records it created are ever deleted; no TTL annotations (webhook issue #32).
It verifies the OPNsense self-signed certificate (ConfigMap `opnsense-ca`, `hostAliases` → `opnsense.internal`)
instead of skipping TLS verification. cert-manager 1.22 issues one Let's Encrypt wildcard `*.avpit.net` by DNS-01
through Cloudflare into Traefik's default TLS secret, so apps need no per-app TLS settings and only the wildcard
appears in public CT logs.

## Consequences
The OPNsense key needs `Services: Unbound` (all of `api/unbound/*`); no narrower privilege covers service status
and reconfigure. `opnsense-ca.pem` must be replaced when the OPNsense certificate changes (expires Sep 2027).
Renewal depends on the Cloudflare token staying valid. Hosts outside `avpit.net` get neither DNS nor a trusted certificate.
