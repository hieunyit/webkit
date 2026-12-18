-- name: stats_audit_range.90d
-- class: stats_audit_range 90 days (PR-09)
-- role: corebench
-- same-as: ref.audit_range.90d
SELECT day, module, action, result, n
  FROM core_api.stats_audit_range((now() AT TIME ZONE 'UTC')::date - 90, (now() AT TIME ZONE 'UTC')::date + 1)
 ORDER BY day, module, action, result;
