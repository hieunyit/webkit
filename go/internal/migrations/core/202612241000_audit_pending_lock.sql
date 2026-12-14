-- +goose Up
-- The drain loop (audit.Service.DrainPlugin) reads the plugin audit queue with FOR UPDATE SKIP LOCKED. PostgreSQL asks
-- for UPDATE on at least one column to lock a row, and 202612221000 revoked UPDATE on the whole table: with the
-- documented app login (member of webkit_app, not the owner) plugin entries were never chained. queued_at only orders
-- the queue and is not covered by anything the app could not already do (it may delete the rows); the entry itself
-- (covered by entry_mac) stays read-only for the app role.
GRANT UPDATE (queued_at) ON core.audit_plugin_pending TO webkit_app;

-- +goose Down
REVOKE UPDATE (queued_at) ON core.audit_plugin_pending FROM webkit_app;
