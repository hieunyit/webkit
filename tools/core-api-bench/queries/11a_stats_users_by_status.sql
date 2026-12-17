-- name: stats_users_by_status
-- class: stats_users_by_status
-- role: corebench
-- same-as: ref.users_by_status
SELECT status, n FROM core_api.stats_users_by_status ORDER BY status;
