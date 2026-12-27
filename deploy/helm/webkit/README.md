# webkit Helm chart

**English** · [Tiếng Việt](README.vi.md)

This chart deploys one webkit application: a Deployment, a migrate Job (hook `pre-install,pre-upgrade`), a CronJob that creates and detaches audit partitions, a NetworkPolicy, a PodDisruptionBudget and, optionally, an Ingress, a ServiceMonitor, a PrometheusRule and a Grafana dashboard.

> **Not published** to an OCI registry. Install it from a checkout of the repository. For the image, see [releasing](../../../docs/en/RELEASING.md).

## Prerequisites

- Kubernetes >= 1.26, PostgreSQL and Redis (the chart installs neither).
- A Secret `webkit-secrets` (`secrets.existingSecret`) for the application pods: `WEBKIT_DB_URL` and `WEBKIT_REDIS_URL` are required; production also needs the keys listed in `secrets.appKeys`.
- A Secret `webkit-migrate-secrets` (`secrets.migrateSecret`) that holds only `WEBKIT_DB_MIGRATE_URL` (the DDL role; it needs `CREATEROLE` to create the plugin roles).
- The database password of each plugin (`pluginDB`). Argo CD and tools that use `helm template` must set `pluginDB.existingSecret`.

## Install

```sh
helm lint deploy/helm/webkit --strict
helm upgrade --install webkit deploy/helm/webkit -n <ns> -f my-values.yaml
```

Set at least `config.app.base_url`, `image.tag` or `image.digest`, `ingress`, and the CIDRs in `networkPolicy.egress` (by default all egress outside the list is blocked).

## Reference

- [values.yaml](values.yaml) (every key is commented), [values.schema.json](values.schema.json).
- The keys under `config:` are rendered into `webkit.yaml`: [configuration reference](../../../docs/en/reference/config.md). Do not put secrets there.
- The [runbook](../../../docs/en/runbook.md) (install, upgrade, rollback) and the [upgrading guide](../../../docs/en/guides/upgrading.md).
