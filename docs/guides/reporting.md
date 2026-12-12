# Reporting data: datasets, exported views, event-built tables (R2)

Three ways for a module or plugin to put numbers on a report. Pick by **who reads** and **how much data**:

| | `module.DatasetProvider` | `plugin_read` view (`<id>_api.*`) | Event-built table |
|---|---|---|---|
| Reader | people (UI, Deps.Datasets on behalf of a user) | another plugin's **code** (its DB role) | the owning module (then usually served as a dataset) |
| Authz | **per viewer**: spec permissions + scope narrowing in the provider | per **plugin role**: approved capability, every row of the view | owner decides; serve it through a dataset for people |
| Cost per read | one aggregate query on the provider's pool (timeout, 8 concurrent, 15 s cache for global holders) | whatever the reader's SQL costs, on the reader's pool | O(1): pre-aggregated rows |
| Use when | a report or dashboard tile | a plugin joins another plugin's counts into its own data (no user in the loop) | the aggregate is too expensive on read (millions of rows, long ranges, cross-module joins) |

Default to a **DatasetProvider**. Use a view only for plugin-to-plugin data flows not tied to a viewer. Build a table
from events when the EXPLAIN of the dataset query does not fit its timeout at production volume.

## 1. DatasetProvider (go/module/dataset.go)

A dataset is a `module.DatasetSpec` plus a `Query` method, listed in `Extensions.Datasets`:

```go
func (m *Module) Extensions() module.Extensions {
	return module.Extensions{Datasets: []module.DatasetProvider{resourcesDataset{m}}}
}

func (resourcesDataset) Dataset() module.DatasetSpec {
	return module.DatasetSpec{
		ID: "inventory.resources", Title: module.I18n{"vi": "...", "en": "Resources by kind"},
		Metrics:    []module.DatasetMetric{{Name: "count", Type: module.DatasetInteger, Aggregation: module.AggCount}},
		Dimensions: []module.DatasetDimension{{Name: "kind", Type: module.DatasetString, Values: []string{"server", "database"}}},
		Filters:    []module.DatasetFilter{{Name: "kind", Type: module.DatasetString, Values: []string{"server", "database"}}},
		Permissions: []string{"resource:read"}, Scoped: true, MaxRows: 500,
	}
}

func (d resourcesDataset) Query(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error) {
	set, err := d.m.deps.Authz.ScopeFilter(ctx, "resource:read", "customer") // the CURRENT viewer
	if err != nil {
		return nil, err
	}
	src := dataset.Source{From: "inventory.resources r",
		Columns: map[string]string{"kind": "r.kind"}, Metrics: map[string]string{"count": "count(*)"}}
	if !set.All {
		src.Where, src.Args = []string{"r.scope_id = ANY($1)"}, []any{set.IDs}
	}
	return dataset.Run(ctx, d.m.pool, d.Dataset(), q, src) // go/platform/dataset
}
```

- **ID** `<module>.<name>` (core: `core.*`). A plugin lists every id in `capabilities.datasets`; an undeclared provider
  marks the plugin failed (violation kind `dataset`).
- **Metrics** are integer/number with an aggregation; **dimensions** are the group-by columns; **filters** are the only
  fields a query may filter on, typed (`string|integer|number|boolean|date|uuid`) with optional `Values` (enum) and
  `Ops` (`eq ne in gte lte`, default `eq ne in`).
- **TimeDimension** names a `date` dimension; queries then take `start_at` / `end_at` (default the last `DefaultDays`
  days, at most `MaxDays`, ceiling 731). `Source.Time` is the **raw** timestamp column the range applies to, so
  partitions are pruned and indexes used; the dimension itself is `(<col> AT TIME ZONE 'UTC')::date`.
- **MaxRows** caps buckets (default 1000, ceiling 10000); **Timeout** default 5 s, ceiling 15 s.
- `go/platform/dataset` builds one `SELECT ... GROUP BY` from trusted expressions: names come only from the spec,
  every user value is a bind parameter. It groups on the raw expressions in a subquery and formats dates/uuids
  outside, so the planner can hash-aggregate.

### Exposure

- In-process: `Deps.Datasets` (`module.DatasetRegistry`: `Catalog`, `Query`). A plugin only reaches the ids in its
  approved `capabilities.datasets_read` (exact, `<module>.*` or `*`); other ids answer `ErrNotFound`.
- HTTP (core spec, tag `reporting`): `GET /datasets` (catalog filtered by the caller's permissions and the plugin
  gate) and `POST /datasets/{dataset_id}:query`. Errors: 403 `permission_denied` (`required_permission` = the dataset
  permission), 404 unknown dataset or plugin disabled, 422 `validation_failed` with a JSON pointer, 503 timeout/busy.

## 2. Authorization rules

1. **Every query runs for the actor in ctx.** No actor (a job, a startup hook) is refused. Plugins query on behalf of
   the request's user; there is no "system" reader of datasets.
2. The registry checks **all** `Permissions` before the provider runs: system-wide, or, for a `Scoped` dataset, held on
   at least one scope. `GET /datasets` lists only datasets that pass this check.
3. A `Scoped` provider **must** narrow rows to the viewer's scopes itself (`Authz.ScopeFilter`); rows without a scope
   are for system-wide holders only. The registry cannot know which row lies in which scope. `core.audit_daily` does
   this for `audit:read` (AUD-06): a scoped auditor counts only the events of its scopes.
4. **Aggregates only.** The registry rejects a result whose columns differ from the requested ones, so a provider
   cannot add an e-mail column. Never declare a dimension that identifies a person (user id, e-mail, name, IP); a
   dimension with very few rows per bucket is as identifying as a raw row.
5. **Row-level output** (one row per object) only when the spec sets `RowLevelPermission`, a permission *stronger*
   than (not one of) `Permissions`, held system-wide, and the query sets `is_row_level`. Never cached; still no
   secrets.
6. **Plugin gate:** datasets of a disabled, failed or pending plugin disappear from the catalog and answer 404.
7. **Cache:** a result is reused for 15 s for the *same actor and the same normalized query*, and only when the actor
   holds every permission system-wide (the result cannot depend on scopes). The permission check runs on every call
   before the cache, so a revoked actor is refused at once; only the numbers may be up to 15 s old. Row-level and
   `NoCache` datasets are never cached. In memory, per process, at most 512 entries.
8. Limits: 8 dataset queries at once per process (the rest wait until their own timeout, then 503), the spec timeout
   per query, and the provider's own pool (a plugin's dataset runs on the plugin's role and pool, under its
   `statement_timeout`).

## 3. Core datasets and stats views

| Dataset | Permission | Dimensions | Source |
|---|---|---|---|
| `core.users_by_status` | `user:manage` | status | `core.users` |
| `core.logins_daily` | `audit:read` (system-wide) | day, result (success/failure) | `core.audit_events` (`auth.login`, `sso.login`, `auth.login_failed`) |
| `core.audit_daily` | `audit:read` (scoped) | day, module, action, result | `core.audit_events` |
| `core.jobs` | `system:manage` | state, kind | `core.jobs` |
| `core.plugins` | `system:manage` | state | `core.plugins` |

The same shapes exist as `core_api.stats_*` views (migration 202612231100) for **plugin roles**:
`stats_users_by_status`, `stats_logins_daily`, `stats_audit_daily`, `stats_jobs`, `stats_plugins`, one
`capabilities.core_read` entry each. A view shows every scope: approving one means the plugin's code sees those counts
whoever the viewer is. Prefer `datasets_read` + `Deps.Datasets` for anything shown to people.

Performance (EXPLAIN on 50k users / 224k audit events in one month / 50k jobs; `tools/perf/explain_reporting.sql`,
run `PERF_SQL=tools/perf/explain_reporting.sql tools/perf/explain.sh <label>`):

| Query | Before | After | Change |
|---|---|---|---|
| audit_daily, 30 days, global | 519 ms, external sort on disk | 177 ms, hash aggregate | `CREATE STATISTICS core.audit_events_daily_stats` (day, module, action) + group on the raw date |
| audit_daily, scoped (3 customers) | 215 ms, full index scan | 0.3 ms | predicate on `scope_module` (leading column of `audit_events_scope`) |
| logins_daily, 30 days | 2.4 ms | 1.0 ms | `audit_events_action` index |
| jobs by state/kind | 89 ms | 66 ms | no index: `core.jobs` is write-hot; an index on (status, name) gives 19 ms but costs every state change |

## 4. Exported views (`plugin_read`, contract §R.4)

The grant mechanics are in plugin-contract.md §R.4. The exporter's side:

1. Declare `capabilities.exports: [resources_summary]`.
2. Create the view in a migration, in schema `<id>_api`, over the plugin's own tables, aggregated and without
   identifying columns. Owned by the plugin role, it reads with the exporter's privileges:

   ```sql
   CREATE VIEW inventory_api.resources_summary WITH (security_barrier) AS
       SELECT r.kind, r.status, COALESCE(r.labels->>'env', '') AS env, r.scope_id, count(*)::bigint AS n
       FROM inventory.resources r GROUP BY 1, 2, 3, 4;
   ```

   Keep a scope column when the data is scoped, so a reader can narrow to its viewer's scopes.
3. A reader declares `requires: [inventory]` and `plugin_read: [inventory.resources_summary]` and selects from
   `inventory_api.resources_summary` (qualified). It gets `USAGE` on `inventory_api` only while both are enabled.
4. The view is a contract: extend it with new columns or new views; never drop or rename a column in place.

A plain-module install (app.Use, tests) runs the same migration: `migrations.Up` creates `<id>_api` when a migration
names it.

## 5. Event-built tables

When a dataset is too slow at production volume, keep a summary table in the module's own schema, updated by an
idempotent event subscription (`Module.Events`, at-least-once delivery) or a periodic job, keyed by the bucket
(`day, kind, scope_id`) with `INSERT ... ON CONFLICT DO UPDATE SET n = n + 1`, and deduplicated by event id. Serve the
table through a DatasetProvider: the authorization rules stay the same, only the source changes. Rebuild it from the
base table with a job when its definition changes.

## 6. BI tools and read replicas

- **Never point a BI tool at the primary** with an application role. Give BI a read replica and a dedicated login role
  with `SELECT` on the `core_api.stats_*` and `<plugin>_api` views only (never `core.*`, which holds PII and the audit
  chain). That role bypasses per-viewer authorization, so who sees the BI dashboards is decided in the BI tool: treat
  the grant like a system-wide `audit:read`.
- For per-viewer numbers outside the app, call `POST /datasets/{id}:query` with the viewer's own API token (a service
  account gets the permissions of its role bindings, scopes included).
- Datasets run on the primary pool today. A replica pool for providers is a deployment change (a second pool) that
  keeps the contract: providers only read, so they can move to a replica when a few seconds of lag are acceptable,
  which the 15 s cache already assumes.
- Long-range or heavy reports belong in event-built tables (§5) or on the replica, never in a longer dataset timeout.

## 7. Sample plugin `plugins/reports`

`isolation: isolated`, `datasets_read: [core.*, inventory.*]`, no `core_read`: saved definitions (1-4 sources of
dataset + query, chart `table|bar|line`, optional `range_days`) in schema `reports`, executed only through
`Deps.Datasets` as the viewer; results are never stored. The built-in report *Overview: users and resources* combines
`core.users_by_status` and `inventory.resources`: an admin sees both; a user with `resource:read` on one customer sees
that customer's resources and a `permission_denied` (`user:manage`) for the users source. The page is a lazy chunk
with a small SVG chart (no chart library, single hue, hover/focus values), a table view for every chart, vi/en strings.
