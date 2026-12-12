-- +goose NO TRANSACTION
-- +goose Up
-- Q1 DBA review (EXPLAIN ANALYZE on 50k users / 2M audit events over 5 monthly partitions, docs/PERF.md "Q — DBA").
-- Spec 7.3: indexes on large tables are built with CREATE INDEX CONCURRENTLY in a migration that runs outside a
-- transaction (goose "NO TRANSACTION": goose runs each statement on its own). A concurrent build that fails leaves an
-- INVALID index behind, so each one is dropped first: re-running the migration after a failure rebuilds it cleanly.

-- users: the super admin lists (last-admin guards LockActiveSuperAdmins / ListActiveSuperAdminsForUpdate, admin
-- summaries, SuperAdminEmails) read the few flagged users instead of the whole table.
DROP INDEX CONCURRENTLY IF EXISTS core.users_super_admin_idx;
CREATE INDEX CONCURRENTLY users_super_admin_idx ON core.users (id) WHERE is_super_admin;

-- invitations: InvitationRevokeOpen / RevokeInvitations filter on user_id (every invite, re-invite, user disable);
-- there was no index on it (seq scan of every invitation ever sent).
DROP INDEX CONCURRENTLY IF EXISTS core.invitations_user_open_idx;
CREATE INDEX CONCURRENTLY invitations_user_open_idx ON core.invitations (user_id) WHERE used_at IS NULL AND revoked_at IS NULL;

-- audit_pii: DeletePIIRange (partition retention) deletes one month by occurred_at, the second column of the PK, i.e.
-- a full scan of every PII row kept online. Rows arrive in occurred_at order, so a BRIN index (a few pages, near-zero
-- insert cost) narrows the scan to that month's blocks.
DROP INDEX CONCURRENTLY IF EXISTS core.audit_pii_occurred_brin;
CREATE INDEX CONCURRENTLY audit_pii_occurred_brin ON core.audit_pii USING brin (occurred_at);

-- login_events: retention (Q1, DeleteOldLoginEvents) by time; append-only, time-ordered -> BRIN.
DROP INDEX CONCURRENTLY IF EXISTS core.login_events_at_brin;
CREATE INDEX CONCURRENTLY login_events_at_brin ON core.login_events USING brin (at);

-- event_deliveries: the audit forward outbox gauges (ForwardOutboxStats, every metrics scrape of every pod) count the
-- open and dead-letter deliveries of one subscription; they are a handful of rows among the delivered ones.
DROP INDEX CONCURRENTLY IF EXISTS core.event_deliveries_open;
CREATE INDEX CONCURRENTLY event_deliveries_open ON core.event_deliveries (subscription) WHERE status IN ('pending', 'running', 'failed');

-- users: GIN -> GiST trigram indexes. SearchUsers ranks a bounded candidate set taken in similarity order
-- (ORDER BY name <-> q LIMIT n), which only GiST can serve (KNN); GiST also serves the ILIKE filter of GET /users?q=,
-- so one trigram index per column instead of two. siglen=64 (default 12): with the default signature a GiST trigram
-- filter that matches nothing still visits ~1000 pages (30-45 ms at 50k users); 64 bytes make it selective
-- (1-2 ms) for ~2x the index size (24 MB for both). Keeping GIN next to GiST does not work: the planner costs the
-- GiST bitmap lower and picks it for plain filters anyway. The new index is built before the old one is dropped.
DROP INDEX CONCURRENTLY IF EXISTS core.users_name_trgm_gist;
CREATE INDEX CONCURRENTLY users_name_trgm_gist ON core.users USING gist (name gist_trgm_ops(siglen = 64));
DROP INDEX CONCURRENTLY IF EXISTS core.users_email_trgm_gist;
CREATE INDEX CONCURRENTLY users_email_trgm_gist ON core.users USING gist ((email::text) gist_trgm_ops(siglen = 64));
DROP INDEX CONCURRENTLY IF EXISTS core.users_name_trgm;
DROP INDEX CONCURRENTLY IF EXISTS core.users_email_trgm;

-- users_last_login_idx (last_login_at) WHERE status = 'active' cannot serve any query: the only filters on
-- last_login_at (inactive users job, GET /users?inactive_days) compare COALESCE(last_login_at, created_at); sorting
-- uses users_last_login_sort_idx. pg_stat_user_indexes: 0 scans under load. One less index to write on every login.
DROP INDEX CONCURRENTLY IF EXISTS core.users_last_login_idx;

-- +goose Down
CREATE INDEX CONCURRENTLY IF NOT EXISTS users_last_login_idx ON core.users (last_login_at) WHERE status = 'active';
CREATE INDEX CONCURRENTLY IF NOT EXISTS users_email_trgm ON core.users USING gin ((email::text) gin_trgm_ops);
CREATE INDEX CONCURRENTLY IF NOT EXISTS users_name_trgm ON core.users USING gin (name gin_trgm_ops);
DROP INDEX CONCURRENTLY IF EXISTS core.users_email_trgm_gist;
DROP INDEX CONCURRENTLY IF EXISTS core.users_name_trgm_gist;
DROP INDEX CONCURRENTLY IF EXISTS core.event_deliveries_open;
DROP INDEX CONCURRENTLY IF EXISTS core.login_events_at_brin;
DROP INDEX CONCURRENTLY IF EXISTS core.audit_pii_occurred_brin;
DROP INDEX CONCURRENTLY IF EXISTS core.invitations_user_open_idx;
DROP INDEX CONCURRENTLY IF EXISTS core.users_super_admin_idx;
