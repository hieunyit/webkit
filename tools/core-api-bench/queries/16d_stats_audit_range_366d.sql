-- name: stats_audit_range.366d
-- class: stats_audit_range 366 days (PR-09, the maximum range)
-- role: corebench
-- same-as: ref.audit_range.366d
SELECT day, module, action, result, n
  FROM core_api.stats_audit_range((now() AT TIME ZONE 'UTC')::date - 365, (now() AT TIME ZONE 'UTC')::date + 1)
 ORDER BY day, module, action, result;
