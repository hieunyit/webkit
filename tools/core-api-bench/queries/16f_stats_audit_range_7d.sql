-- name: stats_audit_range.7d
-- class: stats_audit_range 7 days (PR-09)
-- role: corebench
-- concurrency: yes
-- same-as: ref.audit_range.7d
SELECT day, module, action, result, n
  FROM core_api.stats_audit_range((now() AT TIME ZONE 'UTC')::date - 7, (now() AT TIME ZONE 'UTC')::date + 1)
 ORDER BY day, module, action, result;
