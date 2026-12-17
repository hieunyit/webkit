-- name: ref.inventory.join_filter_owner_name_50
-- class: plugin table JOIN users_public, filter on owner name before LIMIT
-- role: admin
-- params: owner_name_prefix
SELECT r.id, r.name, u.name AS owner_name
  FROM inventory.resources r
  JOIN core.users u ON u.id = r.owner_user_id
 WHERE r.status = 'active' AND u.name ILIKE $1 || '%'
 ORDER BY r.created_at DESC, r.id
 LIMIT 50;
