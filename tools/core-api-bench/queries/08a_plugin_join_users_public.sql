-- name: inventory.join_users_public_50
-- class: plugin table JOIN users_public LIMIT 50
-- role: inventory
-- same-as: ref.inventory.join_users_50
-- concurrency: yes
-- note: plan v2 §4.1 example: newest 50 plugin rows with the owner's name, one SQL JOIN on the view.
SELECT r.id, r.name, r.owner_user_id, u.name AS owner_name, u.status AS owner_status
  FROM inventory.resources r
  LEFT JOIN core_api.users_public u ON u.id = r.owner_user_id
 WHERE r.status = 'active'
 ORDER BY r.created_at DESC, r.id
 LIMIT 50;
