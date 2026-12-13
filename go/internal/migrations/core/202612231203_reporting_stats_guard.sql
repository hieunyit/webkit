-- +goose Up
-- P7 H3 regression (review of wave R): the five R2 statistics views must gate rows through core.plugin_may_read,
-- like users_public since 202612221000. pluginiso.Provision grants SELECT from the compiled manifest, so without the
-- guard an isolated plugin that is pending_approval (or was approved for an older capability set) could read the
-- whole aggregate. The guard is evaluated per view, one capability name per view.
CREATE OR REPLACE VIEW core_api.stats_users_by_status WITH (security_barrier) AS
    SELECT u.status, count(*)::bigint AS n
    FROM core.users u
    WHERE (SELECT core.plugin_may_read('stats_users_by_status'))
    GROUP BY u.status;

CREATE OR REPLACE VIEW core_api.stats_logins_daily WITH (security_barrier) AS
    SELECT (a.occurred_at AT TIME ZONE 'UTC')::date AS day,
           CASE WHEN a.result = 'success' AND a.action <> 'auth.login_failed' THEN 'success' ELSE 'failure' END AS result,
           count(*)::bigint AS n
    FROM core.audit_events a
    WHERE a.action IN ('auth.login', 'sso.login', 'auth.login_failed')
      AND (SELECT core.plugin_may_read('stats_logins_daily'))
    GROUP BY 1, 2;

CREATE OR REPLACE VIEW core_api.stats_audit_daily WITH (security_barrier) AS
    SELECT (a.occurred_at AT TIME ZONE 'UTC')::date AS day, a.module, a.action, a.result, count(*)::bigint AS n
    FROM core.audit_events a
    WHERE (SELECT core.plugin_may_read('stats_audit_daily'))
    GROUP BY 1, 2, 3, 4;

CREATE OR REPLACE VIEW core_api.stats_jobs WITH (security_barrier) AS
    SELECT j.status AS state, j.name AS kind, count(*)::bigint AS n
    FROM core.jobs j
    WHERE (SELECT core.plugin_may_read('stats_jobs'))
    GROUP BY 1, 2;

CREATE OR REPLACE VIEW core_api.stats_plugins WITH (security_barrier) AS
    SELECT CASE WHEN p.state IN ('tripped', 'pending_approval', 'missing') THEN p.state
                WHEN p.enabled THEN 'enabled' ELSE 'disabled' END AS state,
           count(*)::bigint AS n
    FROM core.plugins p
    WHERE (SELECT core.plugin_may_read('stats_plugins'))
    GROUP BY 1;

REVOKE ALL ON core_api.stats_users_by_status, core_api.stats_logins_daily, core_api.stats_audit_daily,
    core_api.stats_jobs, core_api.stats_plugins FROM PUBLIC;

-- +goose Down
CREATE OR REPLACE VIEW core_api.stats_users_by_status WITH (security_barrier) AS
    SELECT u.status, count(*)::bigint AS n FROM core.users u GROUP BY u.status;

CREATE OR REPLACE VIEW core_api.stats_logins_daily WITH (security_barrier) AS
    SELECT (a.occurred_at AT TIME ZONE 'UTC')::date AS day,
           CASE WHEN a.result = 'success' AND a.action <> 'auth.login_failed' THEN 'success' ELSE 'failure' END AS result,
           count(*)::bigint AS n
    FROM core.audit_events a
    WHERE a.action IN ('auth.login', 'sso.login', 'auth.login_failed')
    GROUP BY 1, 2;

CREATE OR REPLACE VIEW core_api.stats_audit_daily WITH (security_barrier) AS
    SELECT (a.occurred_at AT TIME ZONE 'UTC')::date AS day, a.module, a.action, a.result, count(*)::bigint AS n
    FROM core.audit_events a
    GROUP BY 1, 2, 3, 4;

CREATE OR REPLACE VIEW core_api.stats_jobs WITH (security_barrier) AS
    SELECT j.status AS state, j.name AS kind, count(*)::bigint AS n FROM core.jobs j GROUP BY 1, 2;

CREATE OR REPLACE VIEW core_api.stats_plugins WITH (security_barrier) AS
    SELECT CASE WHEN p.state IN ('tripped', 'pending_approval', 'missing') THEN p.state
                WHEN p.enabled THEN 'enabled' ELSE 'disabled' END AS state,
           count(*)::bigint AS n
    FROM core.plugins p GROUP BY 1;

REVOKE ALL ON core_api.stats_users_by_status, core_api.stats_logins_daily, core_api.stats_audit_daily,
    core_api.stats_jobs, core_api.stats_plugins FROM PUBLIC;
