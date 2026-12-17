-- name: ref.plugins
-- class: stats_plugins
-- role: admin
SELECT CASE WHEN state IN ('tripped', 'pending_approval', 'missing') THEN state WHEN enabled THEN 'enabled' ELSE 'disabled' END AS state,
       count(*)::bigint AS n
  FROM core.plugins GROUP BY 1 ORDER BY 1;
