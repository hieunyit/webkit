-- +goose Up
-- R2 (docs/guides/reporting.md): aggregate-only, PII-free statistics views of the core for plugin roles. Each view is
-- one capability (capabilities.core_read: [stats_users_by_status, ...]), granted by pluginiso.Provision like
-- users_public. They expose counts only: no user id, e-mail, name, IP, user agent, actor or target of any event.
-- The core datasets (GET /datasets, core.*) query the base tables directly with the same shape so a time range
-- prunes audit partitions; a plugin reading a view sees every scope, which is why the views are approved capabilities.
--
-- Every view is security_barrier and revoked from PUBLIC (plugin roles get SELECT per core_read).

CREATE OR REPLACE VIEW core_api.stats_users_by_status WITH (security_barrier) AS
    SELECT u.status, count(*)::bigint AS n FROM core.users u GROUP BY u.status;

-- Logins per UTC day: success = auth.login / sso.login, failure = auth.login_failed (and any non-success result).
CREATE OR REPLACE VIEW core_api.stats_logins_daily WITH (security_barrier) AS
    SELECT (a.occurred_at AT TIME ZONE 'UTC')::date AS day,
           CASE WHEN a.result = 'success' AND a.action <> 'auth.login_failed' THEN 'success' ELSE 'failure' END AS result,
           count(*)::bigint AS n
    FROM core.audit_events a
    WHERE a.action IN ('auth.login', 'sso.login', 'auth.login_failed')
    GROUP BY 1, 2;

CREATE OR REPLACE VIEW core_api.stats_audit_daily WITH (security_barrier) AS
    SELECT (a.occurred_at AT TIME ZONE 'UTC')::date AS day, a.module, a.action, a.result,
           a.scope_module, a.scope_kind, a.scope_id, count(*)::bigint AS n
    FROM core.audit_events a
    GROUP BY 1, 2, 3, 4, 5, 6, 7;

CREATE OR REPLACE VIEW core_api.stats_jobs WITH (security_barrier) AS
    SELECT j.status AS state, j.name AS kind, count(*)::bigint AS n FROM core.jobs j GROUP BY 1, 2;

-- State of a plugin as stored (GET /plugins without this pod's own startup check): tripped, pending_approval and
-- missing as is, otherwise enabled or disabled (a DB "failed" is informational, like plugins.Manager.State).
CREATE OR REPLACE VIEW core_api.stats_plugins WITH (security_barrier) AS
    SELECT CASE WHEN p.state IN ('tripped', 'pending_approval', 'missing') THEN p.state
                WHEN p.enabled THEN 'enabled' ELSE 'disabled' END AS state,
           count(*)::bigint AS n
    FROM core.plugins p GROUP BY 1;

REVOKE ALL ON core_api.stats_users_by_status, core_api.stats_logins_daily, core_api.stats_audit_daily,
    core_api.stats_jobs, core_api.stats_plugins FROM PUBLIC;

-- Group estimates for the audit datasets (EXPLAIN in tools/perf/explain_reporting.sql): without them the planner
-- assumes one group per row for (day, module, action) and sorts the month on disk instead of hashing a few hundred
-- groups (518 ms -> 187 ms on 224k events/month). Only ANALYZE pays for it; no write cost.
CREATE STATISTICS IF NOT EXISTS core.audit_events_daily_stats ON ((occurred_at AT TIME ZONE 'UTC')::date), module, action
    FROM core.audit_events;

-- +goose Down
DROP STATISTICS IF EXISTS core.audit_events_daily_stats;
DROP VIEW IF EXISTS core_api.stats_plugins;
DROP VIEW IF EXISTS core_api.stats_jobs;
DROP VIEW IF EXISTS core_api.stats_audit_daily;
DROP VIEW IF EXISTS core_api.stats_logins_daily;
DROP VIEW IF EXISTS core_api.stats_users_by_status;
