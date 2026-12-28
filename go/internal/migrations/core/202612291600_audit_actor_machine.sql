-- expand-exception: widens the actor_type CHECK of audit_events to accept 'machine' (a runner with a core-managed identity); every row that passed the old CHECK passes the new one, no data changes
-- +goose Up
ALTER TABLE core.audit_events DROP CONSTRAINT IF EXISTS audit_events_actor_type_check;
ALTER TABLE core.audit_events ADD CONSTRAINT audit_events_actor_type_check
  CHECK (actor_type IN ('user','service_account','system','machine'));

-- +goose Down
ALTER TABLE core.audit_events DROP CONSTRAINT IF EXISTS audit_events_actor_type_check;
ALTER TABLE core.audit_events ADD CONSTRAINT audit_events_actor_type_check
  CHECK (actor_type IN ('user','service_account','system')) NOT VALID;
