# Reporting data: datasets, exported views, event-built tables (R2)

Three ways for a module or plugin to put numbers on a report. Pick by **who reads** and **how much data**:

| | `module.DatasetProvider` | `plugin_read` view (`<id>_api.*`) | Event-built table |
|---|---|---|---|
| Reader | people (UI, Deps.Datasets on behalf of a user) | another plugin's **code** (its DB role) | the owning module (then usually served as a dataset) |
| Authz | **per viewer**: spec permissions + scope narrowing in the provider | per **plugin role**: approved capability, every row of the view | owner decides; serve it through a dataset for people |
| Cost per read | one aggregate query on the provider's pool (timeout, 2 concurrent per actor, 8 per process, 15 s cache for global holders) | whatever the reader's SQL costs, on the reader's pool | O(1): pre-aggregated rows |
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
- **DrillDown** (optional) names the app page listing the records behind one result row, so a dashboard bar, slice,
  list item or table row opens it: `Path` (an in-app path such as `/admin/iam` or the plugin's own page; no scheme,
  host or query), fixed `Query` (e.g. `tab`), `Params` mapping each dimension to a page parameter (a dimension may map to
  two, e.g. `day` to `from` and `to`), and for time-ranged datasets `FromParam`/`ToParam`, which receive the query
  window (`YYYY-MM-DD`, UTC, `to` inclusive). The UI links a row only when every dimension of the row and every filter of
  the query (the widget's and the dashboard's, single value, `eq`) maps to a parameter: a link never opens a wider list
  than the row counts. The target page must read those parameters from its URL. Core datasets: users by status →
  `/admin/iam?tab=users&status=`, audit per day → `/admin/security?tab=audit&module&action&result&from&to`, jobs →
  `/admin/system?tab=jobs&jstatus&jkind`, plugins → `/admin/system?tab=plugins&pstate` (logins per day has none: the
  audit list cannot filter the three login actions at once).
- `go/platform/dataset` builds one `SELECT ... GROUP BY` from trusted expressions: names come only from the spec,
  every user value is a bind parameter. It groups on the raw expressions in a subquery and formats dates/uuids
  outside, so the planner can hash-aggregate.

### Exposure

- In-process: `Deps.Datasets` (`module.DatasetRegistry`: `Catalog`, `Query`). A plugin only reaches the ids in its
  approved `capabilities.datasets_read` (exact, `<module>.*` or `*`); other ids answer `ErrNotFound`.
- HTTP (core spec, tag `reporting`): `GET /datasets` (catalog filtered by the caller's permissions and the plugin
  gate) and `POST /datasets/{dataset_id}:query`. Errors: 403 `permission_denied` (`required_permission` = the dataset
  permission), 404 unknown dataset or plugin disabled, 422 `validation_failed` with a JSON pointer, 429 above 60 requests per
  minute per actor (both routes share the budget), 503 timeout/busy.

## 2. Authorization rules

1. **Every query runs for the actor in ctx.** No actor (a job, a startup hook) is refused. Plugins query on behalf of
   the request's user; there is no "system" reader of datasets.
2. The registry checks **all** `Permissions` before the provider runs: system-wide, or, for a `Scoped` dataset, held on
   at least one scope. `GET /datasets` lists only datasets that pass this check.
3. A `Scoped` provider **must** narrow rows to the viewer's scopes itself (`Authz.ScopeFilter`); rows without a scope
   are for system-wide holders only. The registry cannot know which row lies in which scope. `core.audit_daily` does
   this for `audit:read` (AUD-06): a scoped auditor counts only the events of its scopes, and buckets of fewer than
   5 events are dropped for it (`dataset.Source.MinCount`, SQL `HAVING count(*) >= n`); a system-wide holder sees
   every bucket. The threshold applies per bucket: it hides single events in a result, it does not stop someone from
   comparing the totals of two overlapping queries.
4. **Aggregates only.** The registry rejects a result whose columns differ from the requested ones, so a provider
   cannot add an e-mail column. Never declare a dimension that identifies a person (user id, e-mail, name, IP); a
   dimension with very few rows per bucket is as identifying as a raw row.
5. **Row-level output** (one row per object) only when the spec sets `RowLevelPermission`, a permission *stronger*
   than (not one of) `Permissions`, held system-wide, and the query sets `is_row_level`. Never cached; still no
   secrets. Columns are checked here too: each one must be a declared dimension or metric with its declared type,
   otherwise the query fails with 500.
6. **Plugin gate:** datasets of a disabled, failed or pending plugin disappear from the catalog and answer 404.
7. **Cache:** a result is reused for 15 s for the *same actor and the same normalized query*, and only when the actor
   holds every permission system-wide (the result cannot depend on scopes). The permission check runs on every call
   before the cache, so a revoked actor is refused at once; only the numbers may be up to 15 s old. Row-level and
   `NoCache` datasets are never cached. In memory, per process, at most 512 entries.
8. Limits: 2 dataset queries at once per actor and 8 per process (the rest wait until their own timeout, then 503),
   60 HTTP requests per minute per actor on `/datasets` and `:query`, the spec timeout
   per query, and the provider's own pool (a plugin's dataset runs on the plugin's role and pool, under its
   `statement_timeout`).

### Cluster-wide ceiling

The caps in rule 8 are **per pod**, like the DB pools; nothing coordinates them between pods:

| | Per pod | Deployment (`R` pods) | 10 pods |
|---|---|---|---|
| Dataset queries at once | 8 (`MaxConcurrent`) | 8 x R | 80 |
| Of one actor | 2 (`MaxPerActor`) | up to 2 x R, if its requests reach every pod | 20 |
| HTTP requests of one actor on `/datasets` | - | 60/min with `limits.rate_limit_store: redis` (default) or `postgres`; 60 x R with `memory` | 60/min |

Two more facts bound the load. Each query ends at its dataset timeout (5 s by default, 15 s at most). Core datasets run
on the core pool, so at most `min(8, db.max_conns)` per pod reach Postgres, inside the connection budget checked at
start; with the default `db.max_conns: 10` that can be 8 of the pod's 10 connections. A plugin's datasets are bounded
by the plugin's own pool. The 60/min limit also covers saved dashboard execution and preview (up to 12 sources), so
dashboard queries share the per-actor rate limit and dataset concurrency caps.

When 8 x R aggregate queries are too many for the primary, the options are, cheapest first (none is built in yet):

1. **Make the per-pod cap configurable** and derive it from a deployment total: `max(2, total / db.expected_replicas)`.
   No coordination and no new dependency, but capacity is unused when the load sits on one pod, and with the
   floor of 2 per pod a large `R` still exceeds the total.
2. **Let Postgres enforce the total**: a separate read-only login role and small pool for core datasets, with
   `CONNECTION LIMIT` on the role. A hard ceiling, and datasets stop competing for the core pool. Costs one more role,
   secret and pool; queries above the limit must be mapped to 503.
3. **A read replica** for that pool (section 6): removes the load from the primary instead of capping it.
4. **Slots in Postgres** (a lease table with `FOR UPDATE SKIP LOCKED`, or advisory locks): an exact total and an exact
   per-actor cap, for an extra round trip per query, lease expiry after a crash and, for session advisory locks, no
   transaction pooling.

Until then, lower the load by using fewer pods for the same capacity or an event-built table (section 5).

## 3. Core datasets and stats views

| Dataset | Permission | Dimensions | Source |
|---|---|---|---|
| `core.users_by_status` | `user:manage` | status | `core.users` |
| `core.logins_daily` | `audit:read` (system-wide) | day, result (success/failure) | `core.audit_events` (`auth.login`, `sso.login`, `auth.login_failed`) |
| `core.audit_daily` | `audit:read` (scoped) | day, module, action, result | `core.audit_events` |
| `core.jobs` | `system:manage` | state, kind | `core.jobs` |
| `core.plugins` | `system:manage` | state | `core.plugins` |

The same counts exist as `core_api.stats_*` views (migrations 202612231100, 202612231101) for **plugin roles**:
`stats_users_by_status`, `stats_logins_daily`, `stats_audit_daily`, `stats_jobs`, `stats_plugins`, one
`capabilities.core_read` entry each. A view shows every scope: approving one means the plugin's code sees those counts
whoever the viewer is. `stats_audit_daily` is `(day, module, action, result, n)`: it has no scope columns, so a plugin
cannot follow one customer's activity through it. Prefer `datasets_read` + `Deps.Datasets` for anything shown to people.

### Global or actor-scoped (PR-09, plan v2 §4.4)

Every `core_api.stats_*` view is a **global** statistic: it has no actor, no scope column and counts every module.
Approving one is a system-level decision about the plugin's code, like a system-wide permission. Numbers that depend
on who is looking (**actor-scoped**: permission, scope, small-bucket suppression) exist only as datasets.

| View | Global equivalent for plugin code | Actor-scoped equivalent (people) | Decision |
|---|---|---|---|
| `stats_users_by_status` | the view | `core.users_by_status` (`user:manage`) | keep: a full aggregate, the view costs what the base table costs (same Index Only Scan, 58 vs 44 buffers; 19 vs 15 ms p50) |
| `stats_logins_daily` | `stats_logins_range(p_from, p_to)` | `core.logins_daily` (`audit:read`, system-wide) | superseded: no partition pruning through the view (17/17 partitions, 789 ms p50; the function 56 ms); deprecation PR-16 |
| `stats_audit_daily` | `stats_audit_range(p_from, p_to)` | `core.audit_daily` (`audit:read`, scoped, buckets < 5 dropped for scoped holders) | superseded: no partition pruning through the view (17/17 partitions, 646 ms p50; the function 96 ms); deprecation PR-16 |
| `stats_jobs` | the view | `core.jobs` (`system:manage`) | keep: full aggregate of a write-hot table, view = base table (same Seq Scan + HashAggregate, 1154 vs 1140 buffers; 51 vs 42 ms p50, 35 vs 38 in the PR-02 baseline); a range would need an index on `core.jobs` that every state change pays for |
| `stats_plugins` | the view | `core.plugins` (`system:manage`) | keep: a dozen rows; the only cost is the `core.plugin_may_read` gate (2.0 vs 0.6 ms p50) |

Benchmark: `tools/core-api-bench` Standard (50k users, 1M audit events over 12 monthly partitions, 50k jobs),
`baselines/standard/summary.md` (before) and `baselines/standard-pr09/summary.md` (after).

### Range functions (migration 202612271100)

Benchmark, Standard, 30 days, same run (`baselines/standard-pr09`, p50 / p95 ms, audit partitions read):

| Query | Before: view | After: function | Base table (`ref.*`) |
|---|---|---|---|
| audit, 30 days | `stats_audit_daily` 646 / 997, 17/17 | `stats_audit_range` 96 / 182, 2/17 | 118 / 145, 2/17 |
| logins, 30 days | `stats_logins_daily` 789 / 923, 17/17 | `stats_logins_range` 56 / 82, 2/17 | 49 / 62 |
| audit, 366 days (the maximum) | - | 1562 / 2115, 13/17 | 876 / 1066, 13/17 |

The runner's EXPLAIN of a function call is a Function Scan; the inner plans (`baselines/standard-pr09/inner/`,
`auto_explain.log_nested_statements` as the plugin role) read `audit_events_2026_11` and `audit_events_2026_12` only:
pruned at plan time with a custom plan, and at executor start-up with a generic plan (`plan_cache_mode =
force_generic_plan`: Append "Subplans Removed": 15). Shared buffers 2979 (function) vs 2945 (base table) vs 22936
(view). The function's inner query runs without parallel workers (the base table uses a Gather), which is why the
366-day maximum costs 1.8x the base table; it stays bounded by the range cap.

```sql
SELECT day, module, action, result, n FROM core_api.stats_audit_range(DATE '2026-11-18', DATE '2026-12-18');
SELECT day, result, n                FROM core_api.stats_logins_range(DATE '2026-11-18', DATE '2026-12-18');
```

- **Capability**: the view each one replaces. `EXECUTE` is granted only when the provisioned `core_read` lists
  `stats_audit_daily` / `stats_logins_daily` and the approval covers it (`grant: capability`,
  `capability: core_read:<view>` in `contracts/core-api/catalog.yaml`); a plugin that holds the view needs no new
  approval and its approval hash does not change. Inside, `core.plugin_caller()` and `core.plugin_may_read('<view>')`
  (approved, plugin enabled and active), else 42501. A core role is refused: the core uses the datasets.
- **Range**: UTC days, `[p_from, p_to)`, both required, `p_from < p_to`, at most 366 days (22023 otherwise). The raw
  `occurred_at` is filtered before grouping, so only the partitions of the range are read; there is no way to ask for
  the whole history. The default range (30 days) belongs to the SDK (plan v2 Agent 07), not to SQL.
- **Columns**: exactly the view's. No scope, actor or target column.
- **Privacy**: `stats_audit_range` drops buckets of fewer than 5 events (`reporting.AuditMinCount`): a plugin role is
  not an actor, and whoever sees the plugin's output may hold less than system-wide `audit:read`, the only case in
  which `core.audit_daily` shows small buckets. This is stricter than `stats_audit_daily`, which keeps every bucket
  and stays unchanged during the transition. A bucket is `(day, module, action, result)` whatever the range, so
  overlapping ranges return the same values for the same bucket and cannot be subtracted to reveal a suppressed one.
  Module and action names of every module stay visible, as in the view (no widening). `stats_logins_range` keeps every
  bucket, like `core.logins_daily` (day and success/failure only).
- **Bucket cap**: `stats_audit_range` refuses more than 50000 buckets (54000, "query a shorter range") instead of
  returning a truncated result; 50000 is about 136 (module, action, result) combinations a day over 366 days (the
  Standard benchmark has 27). `stats_logins_range` has at most 732 buckets.
- **Lifecycle**: `experimental` until the SDK wrapper has used them; then `stable` (allowed by the compatibility rules).

### Plugins that need system statistics without an actor

No plugin in the repository reads a `stats_*` view today (only tests). When one does:

1. Numbers shown to a person: `capabilities.datasets_read` + `Deps.Datasets` with the request's actor
   (`core.audit_daily`, `core.logins_daily`, ...). Permission, scope and small-bucket rules apply per viewer.
2. Code with no viewer (a job, a computation stored in the plugin's own tables): the range functions above, with the
   `core_read` capability of the view, or the three views that stay (`stats_users_by_status`, `stats_jobs`,
   `stats_plugins`).
3. The plugin's own numbers: SQL on its own schema.

Go: `Deps.CoreStats` (PR-10, `AuditRange` / `LoginsRange`, default 30 days, typed rows; isolated plugins only):
docs/guides/core-api/directory.md, section "Go SDK".

### Deprecation plan of stats_audit_daily and stats_logins_daily (PR-16)

- **Consumers**: none in the repository (`grep stats_`: tests only). Outside it, a consumer is any manifest whose
  `capabilities.core_read` lists the view: `core.plugin_grants.core_read` of an installation shows them.
- **Migration path** (no new approval): `SELECT ... FROM core_api.stats_audit_daily WHERE day >= $1` becomes
  `SELECT ... FROM core_api.stats_audit_range($1, $2)` (an upper bound is now required, at most 366 days;
  buckets of fewer than 5 events are no longer returned). `stats_logins_daily` -> `stats_logins_range`, same rows.
- **Timeline** (plan v2 §10, at least two minor versions):
  1. this release (PR-09): functions `experimental`, views `stable`, catalog summaries say "superseded by";
  2. PR-16, next minor: functions `stable`; views `lifecycle: {status: deprecated, replacement: stats_*_range}`;
     `webkit-plugin check` warns on these two `core_read` entries;
  3. removal not before two minor versions after step 2, and only when no approved manifest still declares them.
- **Open point for PR-16**: the functions are granted through the view's `core_read` name. Removing the view also
  removes that name from the catalog (and `module.PluginManifest.Validate` would refuse it), so the removal must
  either keep the name as a capability without a view or move the functions to their own capability with an approval
  migration. Keeping the two views deprecated (they cost nothing unless queried) is the cheaper option.
- **Rollback**: the down migration drops the two functions and restores the grant mapping; the views were never
  changed, so a plugin that still reads them is unaffected.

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

## 7. Core dashboards

Saved definitions (up to 12 sources of dataset + query, chart `table|bar|line|area|donut|kpi`, optional `range_days`)
live in `core.reports`, executed only through `Deps.Datasets` as the viewer; results are never stored. The built-in
dashboard *Overview: users and resources* combines
`core.users_by_status` and `inventory.resources`: an admin sees both; a user with `resource:read` on one customer sees
that customer's resources and a `permission_denied` (`user:manage`) for the users source. The page is a lazy chunk
with a small SVG chart (no chart library, single hue, hover/focus values), a table view for every chart, vi/en strings.
Existing installations migrate saved definitions from `reports.reports` to `core.reports`; the legacy plugin role is
disabled after the copy. The `/reports` API paths remain stable.

**Previous period.** A source of a time-ranged dataset may set `has_previous_period`: the run also queries the window of
the same length just before the current one and returns it as `previous` (`start_at`, `end_at`, `columns`, `rows`),
next to the current `start_at`/`end_at`. It is a second dataset query, under the same per-actor limits; a failure only
drops `previous`. `has_previous_period` on a dataset without `time_dimension` is 422.

**Dashboard filters.** `GET /reports/{id}/results?filter=<field>:<value>` (repeatable; several values of one field
become `in`) and `filters` in the `POST /reports:preview` body narrow every source whose dataset declares a filter of
that name with an allowed operator. The other sources run unchanged and list the field in `ignored_filters`, so the UI
can mark them. Values go through the dataset's own validation (a refused value is that source's `validation_failed`);
a field no visible source can take is 422. Filters only ever narrow: they are added to the saved query, never replace it.

## 8. Make a business module reportable

Expose an aggregate dataset when a module needs reporting; do not make the report plugin read the module's tables.
This keeps the module responsible for its data and the dataset provider responsible for authorization and query cost.

1. **Choose the audience and scope first.** Name the permission the viewer needs, decide which scopes they may query,
   and include only dimensions and metrics that are safe to aggregate. Do not expose identifiers or arbitrary SQL.
2. **Declare the dataset capability.** Register the provider in `Extensions.Datasets`, declare the matching
   `capabilities.datasets` entry, and expose a `DatasetSpec` with localized labels and bounded dimensions, metrics,
   filters, row count, and timeout. Treat the capability ID and its hash as a release contract.
3. **Apply viewer authorization in the provider.** Use the viewer's `Authz.ScopeFilter` and `dataset.Run` query
   helpers; never use a system-wide database role to answer a per-viewer request. Return only grouped rows and honor
   the requested range and row limit.
4. **Test the boundary.** Cover a permitted viewer, a viewer missing the permission, two viewers with different
   scopes, an empty result, the maximum row count, and a timeout. Include a test proving that no identifying columns
   leave the provider. Run `make plugin-sync` and the API, capability, i18n, and budget checks before merging.
5. **Use the core dashboard experience.** The dashboard builder discovers all paginated datasets and presents their
   localized fields. A saved report stores only the query definition; each source runs as the current viewer. Multiple
   metrics can be selected in the chart, the table remains available, and CSV exports only the rows returned to that
   viewer. A truncated-result notice means the dataset row limit was reached; CSV does not bypass that limit.

The current sample report backend accepts at most four sources. Source queries execute sequentially and each dataset
can take up to 15 seconds, so a four-source report can approach 60 seconds in the worst case. The saved report list is
capped at 500. Keep dashboards to a few bounded aggregates; move expensive or long-range analytics to a summary table
or read replica (§5–6), rather than raising per-query limits.
