-- name: stats_audit_range.30d_by_module
-- class: stats_audit_range 30 days (PR-09)
-- role: corebench
-- note: the shape of stats_audit_daily.30d_by_module (day, module) summed over the function's buckets, for the latency
-- note: comparison with the view. Not the same rows by design: the function drops (day, module, action, result) buckets
-- note: of fewer than 5 events (Standard, 30 days: 249 buckets, 496 of 84281 events, mostly result denied), so no same-as.
SELECT day, module, sum(n)::bigint AS n
  FROM core_api.stats_audit_range((now() AT TIME ZONE 'UTC')::date - 30, (now() AT TIME ZONE 'UTC')::date + 1)
 GROUP BY day, module
 ORDER BY day, module;
