-- name: stats_audit_range.30d
-- class: stats_audit_range 30 days (PR-09)
-- role: corebench
-- concurrency: yes
-- same-as: ref.audit_range.30d
-- note: the window of stats_audit_daily.30d_by_module ([today - 30, today + 1) UTC) through the range function: every
-- note: (day, module, action, result) bucket of at least 5 events. Inner plan: auto_explain (see README, PR-09).
SELECT day, module, action, result, n
  FROM core_api.stats_audit_range((now() AT TIME ZONE 'UTC')::date - 30, (now() AT TIME ZONE 'UTC')::date + 1)
 ORDER BY day, module, action, result;
