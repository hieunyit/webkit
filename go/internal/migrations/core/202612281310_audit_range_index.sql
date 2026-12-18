-- +goose Up
-- Plan v2 B3 (docs/DECISIONS.md "v2 B3"): core_api.stats_audit_range for 7 / 30 / 90 days within the budgets of
-- docs/architecture/v2-open-decisions.md (Large: 7 d 150 ms, 30 d 300 ms, 90 d 800 ms, 366 d 2,500 ms).
--
-- Measured on 10,000,000 audit events in 29 monthly partitions (tools/core-api-bench/baselines/search-audit-pr15b/): the
-- query reads occurred_at, module, action and result of every event of the range and aggregates them, but the
-- partitions only had btree (occurred_at DESC, id DESC), (action, occurred_at DESC) and the like: none of them holds all
-- four columns, so every partition that overlaps the range was read as a heap (about 640 bytes a row, 13 rows a page),
-- the first and the last one in full. A covering index (occurred_at) INCLUDE (module, action, result) is 3 times
-- narrower than the heap and answers the query by index-only scans.
--
-- The planner's default costs still pick a heap scan for a partition that the range covers mostly (the heap scan is
-- parallel, the index-only scan of a single range is not), so the function sets the parallel and random-page costs of the
-- statement it runs (function-level SET, as users_search does for its scans; nothing is widened: no session or server
-- setting changes). Index size 547 MB on 10,000,000 events (10% of the 5.4 GB of the table and its indexes); the insert
-- of an audit event costs the same within the noise (about 41 us a row with it, 46 without, 200,000 rows, 3 rounds).
--
-- CREATE INDEX on the partitioned table takes a SHARE lock on every partition while it builds (about 20 s for 10,000,000
-- events), so audit writes wait: run the migration in a window, or build it beforehand without that lock (IF NOT EXISTS
-- makes the migration a no-op afterwards):
--   CREATE INDEX audit_events_range_idx ON ONLY core.audit_events (occurred_at) INCLUDE (module, action, result);
--   for each partition P: CREATE INDEX CONCURRENTLY P_range_idx ON core.P (occurred_at) INCLUDE (module, action, result);
--                         ALTER INDEX core.audit_events_range_idx ATTACH PARTITION core.P_range_idx;
-- New partitions get the index from the parent. The function and its contract are unchanged (same columns, rows, limits,
-- errors, privileges: CREATE OR REPLACE keeps the grants).

CREATE INDEX IF NOT EXISTS audit_events_range_idx ON core.audit_events (occurred_at) INCLUDE (module, action, result);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core_api.stats_audit_range(p_from date, p_to date)
RETURNS TABLE (day date, module text, action text, result text, n bigint)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp
SET parallel_setup_cost = 0 SET parallel_tuple_cost = 0 SET min_parallel_index_scan_size = 0 SET random_page_cost = 1.1 AS $fn$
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

-- +goose Down
DROP INDEX IF EXISTS core.audit_events_range_idx;

-- The definition of 202612271100 (no function-level planner settings).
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
