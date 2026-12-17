-- name: ref.jobs
-- class: stats_jobs
-- role: admin
SELECT status AS state, name AS kind, count(*)::bigint AS n FROM core.jobs GROUP BY 1, 2 ORDER BY 1, 2;
