-- name: ref.inventory.join_users_50
-- class: plugin table JOIN users_public LIMIT 50
-- role: admin
SELECT r.id, r.name, r.owner_user_id, u.name AS owner_name, u.status AS owner_status
  FROM inventory.resources r
  LEFT JOIN core.users u ON u.id = r.owner_user_id
 WHERE r.status = 'active'
 ORDER BY r.created_at DESC, r.id
 LIMIT 50;
