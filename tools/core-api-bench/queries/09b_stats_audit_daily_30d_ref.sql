-- name: ref.audit.30d_by_module
-- class: stats_audit_daily 30 days
-- role: admin
-- note: same days, filtered on occurred_at (partition key) before grouping.
SELECT (a.occurred_at AT TIME ZONE 'UTC')::date AS day, a.module, count(*)::bigint AS n
  FROM core.audit_events a
 WHERE a.occurred_at >= (((now() AT TIME ZONE 'UTC')::date - 30)::timestamp AT TIME ZONE 'UTC')
 GROUP BY 1, 2
 ORDER BY 1, 2;
