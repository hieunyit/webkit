-- name: inventory.two_step_ids_then_any_50
-- class: plugin table page then users_public ANY (two-step)
-- role: inventory
-- same-as: inventory.join_users_public_50
-- concurrency: yes
-- note: batch enrichment (Deps.Users.GetMany): page the plugin table, then one id = ANY over the distinct owners.
SELECT r.id, r.name, r.owner_user_id
  FROM inventory.resources r
 WHERE r.status = 'active'
 ORDER BY r.created_at DESC, r.id
 LIMIT 50;
-- @step
-- params: @prev.owner_user_id
-- enrich: owner_user_id=id
SELECT id, name AS owner_name, status AS owner_status FROM core_api.users_public WHERE id = ANY($1);
