-- name: stats_plugins
-- class: stats_plugins
-- role: corebench
-- same-as: ref.plugins
SELECT state, n FROM core_api.stats_plugins ORDER BY state;
