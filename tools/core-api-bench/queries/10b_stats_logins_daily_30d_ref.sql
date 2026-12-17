-- name: ref.logins.30d
-- class: stats_logins_daily 30 days
-- role: admin
SELECT (a.occurred_at AT TIME ZONE 'UTC')::date AS day,
       CASE WHEN a.result = 'success' AND a.action <> 'auth.login_failed' THEN 'success' ELSE 'failure' END AS result,
       count(*)::bigint AS n
  FROM core.audit_events a
 WHERE a.action IN ('auth.login', 'sso.login', 'auth.login_failed')
   AND a.occurred_at >= (((now() AT TIME ZONE 'UTC')::date - 30)::timestamp AT TIME ZONE 'UTC')
 GROUP BY 1, 2
 ORDER BY 1, 2;
