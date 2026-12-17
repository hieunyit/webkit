-- name: stats_jobs
-- class: stats_jobs
-- role: corebench
-- same-as: ref.jobs
SELECT state, kind, n FROM core_api.stats_jobs ORDER BY state, kind;
