-- name: stats_logins_range.7d
-- class: stats_logins_range 7 days (PR-09)
-- role: corebench
-- same-as: ref.logins.7d
-- note: the window of stats_logins_daily.7d ([today - 7, today + 1) UTC) through the range function (no threshold:
-- note: the same rows as the view and as the base table). Inner plan: auto_explain (see README, PR-09).
SELECT day, result, n
  FROM core_api.stats_logins_range((now() AT TIME ZONE 'UTC')::date - 7, (now() AT TIME ZONE 'UTC')::date + 1)
 ORDER BY day, result;
