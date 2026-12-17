-- name: stats_audit_daily.30d_by_module
-- class: stats_audit_daily 30 days
-- role: corebench
-- same-as: ref.audit.30d_by_module
-- note: the last 30 UTC days (+ today) per day and module, filtered on the view's day column.
SELECT day, module, sum(n)::bigint AS n FROM core_api.stats_audit_daily
 WHERE day >= (now() AT TIME ZONE 'UTC')::date - 30
 GROUP BY day, module
 ORDER BY day, module;
