-- +goose Up
-- G6 perf pass (EXPLAIN ANALYZE on 50k users / 200k audit events / 50k jobs, docs/PERF.md). Expand-only: indexes.
-- Users list: default sort (created_at DESC, id), order_by=name|email|-last_login_at, all keyset-friendly (spec 4, 9.2).
CREATE INDEX users_created_idx    ON core.users (created_at DESC, id);
CREATE INDEX users_name_sort_idx  ON core.users (lower(name), id);
CREATE INDEX users_email_sort_idx ON core.users (lower(email::text), id);
CREATE INDEX users_last_login_sort_idx ON core.users (last_login_at DESC NULLS LAST, id);
-- Jobs list filtered by module (kind and status filters are already served by jobs_name / jobs_status).
CREATE INDEX jobs_module_idx ON core.jobs (module, created_at DESC, id DESC);
-- Audit: filter by target_id alone (object history without target_type) used to scan every partition.
-- (target_id, occurred_at DESC) also serves target_type+target_id, so it replaces audit_events_target.
CREATE INDEX audit_events_target_id ON core.audit_events (target_id, occurred_at DESC) WHERE target_id IS NOT NULL;
DROP INDEX core.audit_events_target;

-- +goose Down
CREATE INDEX audit_events_target ON core.audit_events (target_type, target_id, occurred_at DESC) WHERE target_id IS NOT NULL;
DROP INDEX core.audit_events_target_id;
DROP INDEX core.jobs_module_idx;
DROP INDEX core.users_last_login_sort_idx;
DROP INDEX core.users_email_sort_idx;
DROP INDEX core.users_name_sort_idx;
DROP INDEX core.users_created_idx;
