-- +goose Up
-- EXT M4: SCIM may only lock/rename accounts it provisioned. Before this release POST /scim/v2/Users did not set
-- users.scim_managed, so mark the accounts SCIM created (recorded by the scim.user_created audit event).
UPDATE core.users u SET scim_managed = true
WHERE u.scim_managed = false
  AND EXISTS (SELECT 1 FROM core.audit_events e
              WHERE e.action = 'scim.user_created' AND e.target_type = 'user' AND e.target_id = u.id);

-- +goose Down
SELECT 1;
