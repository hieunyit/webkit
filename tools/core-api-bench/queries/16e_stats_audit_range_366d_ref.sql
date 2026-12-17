-- name: ref.audit_range.366d
-- class: stats_audit_range 366 days (PR-09, the maximum range)
-- role: admin
SELECT (a.occurred_at AT TIME ZONE 'UTC')::date AS day, a.module, a.action, a.result, count(*)::bigint AS n
  FROM core.audit_events a
 WHERE a.occurred_at >= (((now() AT TIME ZONE 'UTC')::date - 365)::timestamp AT TIME ZONE 'UTC')
   AND a.occurred_at < (((now() AT TIME ZONE 'UTC')::date + 1)::timestamp AT TIME ZONE 'UTC')
 GROUP BY 1, 2, 3, 4
HAVING count(*) >= 5
 ORDER BY 1, 2, 3, 4;
