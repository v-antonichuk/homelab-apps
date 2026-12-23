# 0005 - App Store creates a namespace per category

## Context
The store offered only namespaces that already existed and were listed in `STORE_NAMESPACES`, so every new
kind of app needed a namespace made by hand first. The catalog's 20 categories group the apps already.

## Decision
A fixed table maps categories to ten namespaces (`STORE_CATEGORY_NAMESPACES` replaces it). The install form
pre-selects the app's category namespace and, when it doesn't exist, creates it through Portainer as the
signed-in user before installing. Only names from the table can be created, never system ones, `default` or
`kube-*`; Monitoring maps to `observability` to keep apps out of the cluster's `monitoring`.

## Consequences
Users need Portainer's right to create namespaces for a first install in a category. New namespaces get the
cluster default pod security (Talos: `baseline`), and are never deleted by the store.
