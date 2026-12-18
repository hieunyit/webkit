-- name: stats_logins_range.90d
-- class: stats_logins_range 90 days (PR-09)
-- role: corebench
-- same-as: ref.logins.90d
-- note: the window of stats_logins_daily.90d ([today - 90, today + 1) UTC) through the range function (no threshold:
-- note: the same rows as the view and as the base table). Inner plan: auto_explain (see README, PR-09).
SELECT day, result, n
  FROM core_api.stats_logins_range((now() AT TIME ZONE 'UTC')::date - 90, (now() AT TIME ZONE 'UTC')::date + 1)
 ORDER BY day, result;
