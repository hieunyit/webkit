-- name: ref.users_by_status
-- class: stats_users_by_status
-- role: admin
SELECT status, count(*)::bigint AS n FROM core.users GROUP BY status ORDER BY status;
