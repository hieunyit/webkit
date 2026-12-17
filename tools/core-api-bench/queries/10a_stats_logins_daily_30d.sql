-- name: stats_logins_daily.30d
-- class: stats_logins_daily 30 days
-- role: corebench
-- same-as: ref.logins.30d
SELECT day, result, n FROM core_api.stats_logins_daily
 WHERE day >= (now() AT TIME ZONE 'UTC')::date - 30
 ORDER BY day, result;
