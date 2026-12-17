-- +goose Up
-- Range-bound statistics for plugin roles (plan v2 §4.4, PR-09; docs/guides/reporting.md §3).
--
-- core_api.stats_audit_daily and core_api.stats_logins_daily group the whole audit log by
-- (occurred_at AT TIME ZONE 'UTC')::date and expose only that expression: a filter on `day` cannot reach the partition
-- key, so every query reads every partition (gap G6; core-api-bench Standard: 17/17 partitions, 653 ms / 458 ms p50 for
-- 30 days). The two functions below take the UTC range [p_from, p_to) first and filter the raw occurred_at before
-- grouping, so PostgreSQL prunes the monthly partitions outside it (plan-time with a custom plan, executor start-up with
-- a generic one).
--
--   * Same capability as the view each one replaces: EXECUTE only for a plugin role whose provisioned core_read lists
--     the view and whose approval covers it (core.core_api_function_capability -> 'core_read:<view>',
--     core.plugin_core_api_allowed below, pluginiso.Grants.HasCapability); inside, core.plugin_caller() (a plugin role,
--     no shared prefix) and core.plugin_may_read('<view>') (approved, enabled and active, as the view's row gate),
--     else 42501. Nothing new is granted to a plugin that does not hold the view already.
--   * UTC days, [p_from, p_to), both required, p_from < p_to, at most 366 days (22023 otherwise): no full-history scan.
--     The default range (30 days) belongs to the SDK, not to SQL.
--   * Same columns as the view (no scope column, no actor, no target). stats_audit_range drops buckets of fewer than 5
--     events (reporting.AuditMinCount, the rule of core.audit_daily for a viewer who is not a system-wide audit:read
--     holder): a plugin role is not an actor, whoever reads the plugin's output may hold less than system-wide
--     audit:read. The bucket is (day, module, action, result), whatever the range, so overlapping ranges return the same
--     bucket values and cannot be differenced into a suppressed one. stats_logins_range keeps every bucket, as
--     core.logins_daily does (day and success/failure only).
--   * Bucket cap: stats_audit_range refuses (54000) more than 50000 buckets instead of returning a truncated result
--     (about 136 (module, action, result) combinations a day over 366 days; the core-api-bench Standard data has 27);
--     stats_logins_range has at most 2 x 366 buckets by construction.
-- The views stay unchanged for the transition (deprecation plan: docs/guides/reporting.md §3, PR-16).

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core_api.stats_audit_range(p_from date, p_to date)
RETURNS TABLE (day date, module text, action text, result text, n bigint)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
#variable_conflict use_column
DECLARE
  v_from timestamptz;
  v_to   timestamptz;
  v_rows bigint;
BEGIN
  PERFORM core.plugin_caller(); -- 42501 for a role that is not a plugin role
  IF NOT core.plugin_may_read('stats_audit_daily') THEN
    RAISE EXCEPTION 'core_api: stats_audit_range needs core_read stats_audit_daily, approved, and an enabled, active plugin'
      USING ERRCODE = '42501';
  END IF;
  IF p_from IS NULL OR p_to IS NULL OR p_from >= p_to OR p_to - p_from > 366 THEN
    RAISE EXCEPTION 'core_api: stats_audit_range needs p_from < p_to, at most 366 days apart (UTC days, [p_from, p_to))'
      USING ERRCODE = '22023';
  END IF;
  v_from := p_from::timestamp AT TIME ZONE 'UTC';
  v_to   := p_to::timestamp AT TIME ZONE 'UTC';
  RETURN QUERY
    SELECT (a.occurred_at AT TIME ZONE 'UTC')::date, a.module, a.action, a.result, count(*)::bigint
      FROM core.audit_events a
     WHERE a.occurred_at >= v_from AND a.occurred_at < v_to
     GROUP BY 1, 2, 3, 4
    HAVING count(*) >= 5
     ORDER BY 1, 2, 3, 4
     LIMIT 50001;
  GET DIAGNOSTICS v_rows = ROW_COUNT;
  IF v_rows > 50000 THEN
    RAISE EXCEPTION 'core_api: stats_audit_range: more than 50000 buckets' USING ERRCODE = '54000',
      HINT = 'Query a shorter range.';
  END IF;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.stats_audit_range(date, date) FROM PUBLIC;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core_api.stats_logins_range(p_from date, p_to date)
RETURNS TABLE (day date, result text, n bigint)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
#variable_conflict use_column
DECLARE
  v_from timestamptz;
  v_to   timestamptz;
BEGIN
  PERFORM core.plugin_caller(); -- 42501 for a role that is not a plugin role
  IF NOT core.plugin_may_read('stats_logins_daily') THEN
    RAISE EXCEPTION 'core_api: stats_logins_range needs core_read stats_logins_daily, approved, and an enabled, active plugin'
      USING ERRCODE = '42501';
  END IF;
  IF p_from IS NULL OR p_to IS NULL OR p_from >= p_to OR p_to - p_from > 366 THEN
    RAISE EXCEPTION 'core_api: stats_logins_range needs p_from < p_to, at most 366 days apart (UTC days, [p_from, p_to))'
      USING ERRCODE = '22023';
  END IF;
  v_from := p_from::timestamp AT TIME ZONE 'UTC';
  v_to   := p_to::timestamp AT TIME ZONE 'UTC';
  -- success = auth.login / sso.login with result success; failure = auth.login_failed or any other result (the view)
  RETURN QUERY
    SELECT (a.occurred_at AT TIME ZONE 'UTC')::date,
           CASE WHEN a.result = 'success' AND a.action <> 'auth.login_failed' THEN 'success' ELSE 'failure' END,
           count(*)::bigint
      FROM core.audit_events a
     WHERE a.action IN ('auth.login', 'sso.login', 'auth.login_failed')
       AND a.occurred_at >= v_from AND a.occurred_at < v_to
     GROUP BY 1, 2
     ORDER BY 1, 2;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core_api.stats_logins_range(date, date) FROM PUBLIC;

-- +goose StatementBegin
-- As 202612271000_core_api_directory.sql (PR-07, its seven read functions kept), plus the two range functions
-- (capability 'core_read:<view>': the view they replace). Keep in step with contracts/core-api/catalog.yaml
-- (TestCoreAPICatalogGrantsMatchSQL). The entries of PR-07 name functions that exist only once that migration ran; an
-- entry without a function grants nothing.
CREATE OR REPLACE FUNCTION core.core_api_function_capability(p_name text) RETURNS text
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT CASE p_name WHEN 'publish_event'      THEN 'events_publish'
                     WHEN 'enqueue_job'        THEN 'jobs'
                     WHEN 'audit_append'       THEN 'audit_actions'
                     WHEN 'notify_send'        THEN 'notify'
                     WHEN 'users_search'       THEN 'core_read:users_directory'
                     WHEN 'users_page'         THEN 'core_read:users_directory'
                     WHEN 'groups_search'      THEN 'core_read:groups_public'
                     WHEN 'groups_page'        THEN 'core_read:groups_public'
                     WHEN 'group_members_page' THEN 'core_read:group_members_public'
                     WHEN 'user_groups_page'   THEN 'core_read:group_members_public'
                     WHEN 'group_has_member'   THEN 'core_read:group_members_public'
                     WHEN 'stats_audit_range'  THEN 'core_read:stats_audit_daily'
                     WHEN 'stats_logins_range' THEN 'core_read:stats_logins_daily' END
$fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.core_api_function_capability(text) FROM PUBLIC;

-- +goose StatementBegin
-- Byte for byte the definition of 202612271000_core_api_directory.sql (PR-07), repeated so this migration grants its
-- functions on a database where PR-07 has not run yet: as 202612261000_core_api_grants.sql, plus capability
-- 'core_read:<view>' for every view of the provisioned core_read that the approval covers (no core.plugins row: first
-- start, all of them). For a function the approval is a privilege; for the view it stays the row gate.
CREATE OR REPLACE FUNCTION core.plugin_core_api_allowed(p_plugin text) RETURNS text[]
LANGUAGE plpgsql STABLE SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE g core.plugin_grants; a jsonb; caps text[] := '{}'; reads text[];
BEGIN
  SELECT * INTO g FROM core.plugin_grants WHERE plugin_id = p_plugin;
  IF NOT FOUND THEN
    RETURN '{}';
  END IF;
  reads := g.core_read;
  SELECT p.approved_capabilities INTO a FROM core.plugins p WHERE p.id = p_plugin;
  IF FOUND THEN
    a := coalesce(a, '{}'::jsonb);
    g.audit_actions  := core.plugin_approved_list(g.audit_actions, a -> 'audit_actions');
    g.events_publish := core.plugin_approved_list(g.events_publish, a -> 'events_publish');
    g.jobs           := core.plugin_approved_list(g.jobs, a -> 'jobs');
    g.notify         := g.notify AND coalesce(a -> 'notify' = 'true'::jsonb, false);
    reads            := core.plugin_approved_list(g.core_read, a -> 'core_read');
    -- g.core_read is not narrowed: the approval of a view is the row gate of core.plugin_may_read
  END IF;
  IF cardinality(g.audit_actions) > 0 THEN caps := caps || 'audit_actions'::text; END IF;
  IF cardinality(g.events_publish) > 0 THEN caps := caps || 'events_publish'::text; END IF;
  IF cardinality(g.jobs) > 0 THEN caps := caps || 'jobs'::text; END IF;
  IF g.notify THEN caps := caps || 'notify'::text; END IF;
  caps := caps || ARRAY(SELECT 'core_read:' || v FROM unnest(coalesce(reads, '{}')) v);
  RETURN ARRAY(
    SELECT c.relname::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
     WHERE n.nspname = 'core_api' AND c.relkind = 'v' AND c.relname::text = ANY (g.core_read)
    UNION
    SELECT p.proname::text FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
     WHERE n.nspname = 'core_api' AND core.core_api_function_capability(p.proname::text) = ANY (caps)
    ORDER BY 1);
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION core.plugin_core_api_allowed(text) FROM PUBLIC;

-- Existing installations: approved plugins with core_read stats_audit_daily / stats_logins_daily get EXECUTE on the
-- matching function now (the next migrate job and core start re-run it); nobody else gets anything.
SELECT core.plugin_core_api_apply();

-- +goose Down
-- The two functions go (and with them every EXECUTE on them); the mapping returns to its 202612271000 (PR-07)
-- definition. core.plugin_core_api_allowed stays: it is the PR-07 definition (202612271000 restores the PR-04 one when it
-- is rolled back itself). The views were never changed.
DROP FUNCTION IF EXISTS core_api.stats_audit_range(date, date);
DROP FUNCTION IF EXISTS core_api.stats_logins_range(date, date);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.core_api_function_capability(p_name text) RETURNS text
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $fn$
  SELECT CASE p_name WHEN 'publish_event'      THEN 'events_publish'
                     WHEN 'enqueue_job'        THEN 'jobs'
                     WHEN 'audit_append'       THEN 'audit_actions'
                     WHEN 'notify_send'        THEN 'notify'
                     WHEN 'users_search'       THEN 'core_read:users_directory'
                     WHEN 'users_page'         THEN 'core_read:users_directory'
                     WHEN 'groups_search'      THEN 'core_read:groups_public'
                     WHEN 'groups_page'        THEN 'core_read:groups_public'
                     WHEN 'group_members_page' THEN 'core_read:group_members_public'
                     WHEN 'user_groups_page'   THEN 'core_read:group_members_public'
                     WHEN 'group_has_member'   THEN 'core_read:group_members_public' END
$fn$;
-- +goose StatementEnd
