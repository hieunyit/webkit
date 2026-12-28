# webkit Helm chart

**English** · [Tiếng Việt](README.vi.md)

This chart deploys one webkit application: a Deployment, a migrate Job (hook `pre-install,pre-upgrade`), a CronJob that creates and detaches audit partitions, a NetworkPolicy, a PodDisruptionBudget and, optionally, a CronJob that checks the audit hash chain, an Ingress, a ServiceMonitor, a PrometheusRule and a Grafana dashboard.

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

## Checking the audit hash chain

| Key | Default | Meaning |
|---|---|---|
| `auditVerify.enabled` | `false` | CronJob that runs `audit-verify` (read-only) with the app's Secret and ConfigMap. Turn it on together with `config.audit.tamper_evidence: hash_chain`. |
| `auditVerify.schedule` | `47 3 * * *` | Keep it away from `partitions.schedule`: DDL on the partitions has to wait while the check runs. |
| `auditVerify.args` | `["audit-verify","--json"]` | Add `--anchor`, `<seq>:<hash>` to compare with an anchor kept outside the database (a fixed one stops working once retention removes its event), `--legacy-before`, `<seq>` if the chain has events from before the keyed hash, and `--first-seq`, `<seq>` or `--accept-gap`, `<prev>:<next>` for a [missing start](../../../docs/en/guides/audit-hash-chain.md#a-missing-start) or a [hole](../../../docs/en/guides/audit-hash-chain.md#accepting-a-hole) you have explained, and `--accept-unchained`, `<n>` for [events outside the chain](../../../docs/en/guides/audit-hash-chain.md#events-outside-the-chain) you have confirmed. |
| `auditVerify.staleAfterSeconds` | `176400` | `WebkitAuditVerifyStale` fires when no run has succeeded for this long. Keep it above two periods of the schedule. |
| `auditVerify.activeDeadlineSeconds` | `3600` | If a long chain cannot be checked in time, the Job fails. |

**Without `--anchor` the CronJob cannot detect a wiped chain or a cut end** ([why](../../../docs/en/guides/audit-hash-chain.md#anchors-outside-the-database)). When you turn the chain off, set `auditVerify.enabled=false`.

Only a `valid` result succeeds. Exit status 3 (invalid chain) fails the Job at once, every other failure is retried twice ([results and what to do](../../../docs/en/guides/audit-hash-chain.md#results)). With `metrics.prometheusRule.enabled` and **kube-state-metrics** in the cluster: `WebkitAuditChainInvalid`, `WebkitAuditVerifyFailed` and `WebkitAuditVerifyStale` ([when each fires and how to clear it](../../../docs/en/guides/audit-hash-chain.md#scheduling)).

## Reference

- [values.yaml](values.yaml) (every key is commented), [values.schema.json](values.schema.json).
- The keys under `config:` are rendered into `webkit.yaml`: [configuration reference](../../../docs/en/reference/config.md). Do not put secrets there.
- The [runbook](../../../docs/en/runbook.md) (install, upgrade, rollback) and the [upgrading guide](../../../docs/en/guides/upgrading.md).
