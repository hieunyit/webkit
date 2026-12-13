-- +goose Up
-- R2 security review (Low): core_api.stats_audit_daily exposed scope_module/scope_kind/scope_id with per-day counts, so
-- a plugin reading it could follow the activity of one customer down to single events. The view keeps the system-wide
-- counts by day, module, action and result only; scope filtering stays inside the core dataset core.audit_daily
-- (which also suppresses buckets below 5 events for scope-limited viewers). A plugin role that had core_read
-- stats_audit_daily gets its SELECT back from pluginiso.Provision at the end of the same migrate run.
-- The plugin_may_read guard (also set on every stats view by 202612231203) is included here, so the view is guarded
-- whatever the order: goose applies missing versions out of order.
DROP VIEW IF EXISTS core_api.stats_audit_daily;
CREATE VIEW core_api.stats_audit_daily WITH (security_barrier) AS
    SELECT (a.occurred_at AT TIME ZONE 'UTC')::date AS day, a.module, a.action, a.result, count(*)::bigint AS n
    FROM core.audit_events a
    WHERE (SELECT core.plugin_may_read('stats_audit_daily'))
    GROUP BY 1, 2, 3, 4;
REVOKE ALL ON core_api.stats_audit_daily FROM PUBLIC;

-- +goose Down
DROP VIEW IF EXISTS core_api.stats_audit_daily;
CREATE VIEW core_api.stats_audit_daily WITH (security_barrier) AS
    SELECT (a.occurred_at AT TIME ZONE 'UTC')::date AS day, a.module, a.action, a.result,
           a.scope_module, a.scope_kind, a.scope_id, count(*)::bigint AS n
    FROM core.audit_events a
    GROUP BY 1, 2, 3, 4, 5, 6, 7;
REVOKE ALL ON core_api.stats_audit_daily FROM PUBLIC;
