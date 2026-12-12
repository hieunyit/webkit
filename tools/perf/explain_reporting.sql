-- R2: EXPLAIN (ANALYZE, BUFFERS) of the core dataset queries exactly as go/platform/dataset builds them (default
-- 30-day range, Limit+1). Run: PERF_SQL=tools/perf/explain_reporting.sql tools/perf/explain.sh r2
\set ON_ERROR_STOP off
\echo @@ R1 core.users_by_status group_by status
EXPLAIN (ANALYZE, BUFFERS) SELECT s."status" AS "status", s."count" FROM (SELECT u.status AS "status", (count(*))::bigint AS "count" FROM core.users u GROUP BY 1) s ORDER BY s."status" ASC NULLS LAST LIMIT 11;
\echo @@ R2 core.logins_daily group_by day,result (30 days)
EXPLAIN (ANALYZE, BUFFERS) SELECT to_char(s."day", 'YYYY-MM-DD') AS "day", s."result" AS "result", s."count" FROM (SELECT (a.occurred_at AT TIME ZONE 'UTC')::date AS "day", CASE WHEN a.result = 'success' AND a.action <> 'auth.login_failed' THEN 'success' ELSE 'failure' END AS "result", (count(*))::bigint AS "count" FROM core.audit_events a WHERE (a.action IN ('auth.login', 'sso.login', 'auth.login_failed')) AND (a.occurred_at >= now() - interval '30 days') AND (a.occurred_at < now()) GROUP BY 1, 2) s ORDER BY s."day" ASC NULLS LAST, s."result" ASC NULLS LAST LIMIT 1001;
\echo @@ R3 core.audit_daily group_by day,module (30 days, global holder)
EXPLAIN (ANALYZE, BUFFERS) SELECT to_char(s."day", 'YYYY-MM-DD') AS "day", s."module" AS "module", s."count" FROM (SELECT (a.occurred_at AT TIME ZONE 'UTC')::date AS "day", a.module AS "module", (count(*))::bigint AS "count" FROM core.audit_events a WHERE (a.occurred_at >= now() - interval '30 days') AND (a.occurred_at < now()) GROUP BY 1, 2) s ORDER BY s."day" ASC NULLS LAST, s."module" ASC NULLS LAST LIMIT 2001;
\echo @@ R4 core.audit_daily group_by action, scoped holder (3 scopes)
EXPLAIN (ANALYZE, BUFFERS) SELECT s."action" AS "action", s."count" FROM (SELECT a.action AS "action", (count(*))::bigint AS "count" FROM core.audit_events a WHERE ((a.scope_module = 'inventory' AND a.scope_kind = 'customer' AND a.scope_id = ANY('{01900000-0000-7000-8000-00000000c001,01900000-0000-7000-8000-00000000c002,01900000-0000-7000-8000-00000000c003}'::uuid[]))) AND (a.occurred_at >= now() - interval '30 days') AND (a.occurred_at < now()) GROUP BY 1) s ORDER BY s."action" ASC NULLS LAST LIMIT 2001;
\echo @@ R5 core.jobs group_by state,kind
EXPLAIN (ANALYZE, BUFFERS) SELECT s."state" AS "state", s."kind" AS "kind", s."count" FROM (SELECT j.status AS "state", j.name AS "kind", (count(*))::bigint AS "count" FROM core.jobs j GROUP BY 1, 2) s ORDER BY s."state" ASC NULLS LAST, s."kind" ASC NULLS LAST LIMIT 501;
\echo @@ R6 core.plugins group_by state
EXPLAIN (ANALYZE, BUFFERS) SELECT s."state" AS "state", s."count" FROM (SELECT CASE WHEN p.state IN ('tripped', 'pending_approval', 'missing') THEN p.state WHEN p.enabled THEN 'enabled' ELSE 'disabled' END AS "state", (count(*))::bigint AS "count" FROM core.plugins p GROUP BY 1) s ORDER BY s."state" ASC NULLS LAST LIMIT 11;
-- R3 needs core.audit_events_daily_stats (migration 202612231100) for the hash aggregate.
\echo @@ R7 inventory.resources group_by kind,status,env (scoped, provider on the plugin's own table)
EXPLAIN (ANALYZE, BUFFERS) SELECT s."kind" AS "kind", s."status" AS "status", s."env" AS "env", s."count" FROM (SELECT r.kind AS "kind", r.status AS "status", COALESCE(r.labels->>'env', '') AS "env", (count(*))::bigint AS "count" FROM inventory.resources r WHERE (r.scope_id = ANY('{01900000-0000-7000-8000-00000000c001}'::uuid[])) GROUP BY 1, 2, 3) s ORDER BY s."kind" ASC NULLS LAST LIMIT 501;
