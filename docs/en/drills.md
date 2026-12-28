# Operations drill record

## 2026-12-14: local test cluster
Environment: single-node k3s v1.30.6 in Docker on a development machine; `app.deploy_env=production`; Postgres 16 with TLS and a private CA, `sslmode=verify-full`; roles from `deploy/db-roles.sql`; 2 app pods. Another pod called the API continuously through the Service (about 10 requests/second) to count errors. The data set was very small, so the recovery times below do **not** represent production.

| Drill | Result |
|---|---|
| Fresh install | The migrate Job finished, 2 pods ready after 15 seconds |
| Upgrade, `helm rollback`, upgrade again | 773/773 requests returned 200. Both versions have the same schema, so rollback across a migration was not tested |
| Force-delete a pod | 265/265 requests returned 200, a new pod came up after a few seconds |
| `partitions` CronJob run by hand | Passed |
| Database lost for about 40 seconds | Pods became not ready, then recovered on their own; no pod restarted |
| Point-in-time recovery (PITR) | Exact target: 3 records deleted after the target came back, records added after it were gone. 25 seconds from creating the new instance to the app serving |
| Turning `migrate.enabled` on/off on a running release | Passed after the ServiceAccount fix |

Bugs found and fixed: the chart could not mount a private Postgres CA; `webkit_app` lacked row-lock permission on `core.audit_plugin_pending`, so plugin audit entries stayed in the queue; changing `migrate.enabled` made `helm upgrade` fail.

Not drilled yet: a multi-node cluster, a real ingress, Argo CD, CloudNativePG/pgBackRest with an object store outside the cluster, production-size data, rollback across a migration.
