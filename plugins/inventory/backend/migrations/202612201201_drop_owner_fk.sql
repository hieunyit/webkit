-- +goose Up
-- P5: inventory is a plugin; its role has no privilege on the core schema and its SQL never names it. The owner is
-- checked through core_api.users_public (Deps.Users) instead of a foreign key. Installs that ran the original
-- 202612110001 still have the constraint: drop it (no-op on new installs).
ALTER TABLE inventory.resources DROP CONSTRAINT IF EXISTS resources_owner_fk;

-- +goose Down
-- Not restored: a plugin table never references the core schema.
SELECT 1;
