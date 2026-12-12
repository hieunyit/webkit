-- +goose Up
-- Q1 (DBA review, docs/PERF.md "Q — DBA", docs/guides/postgres-tuning.md): per-table autovacuum and fillfactor for the
-- high-churn tables. ALTER TABLE ... SET (storage parameters) takes SHARE UPDATE EXCLUSIVE: reads and writes go on.
-- fillfactor only applies to pages written from now on.
--
-- The server default (autovacuum_vacuum_scale_factor 0.2 + threshold 50) waits until 20% of a table is dead. On a
-- table that is rewritten many times an hour that is minutes to hours of bloat, and index scans walk the dead tuples
-- (a sessions or jobs table of 50k live rows read like one of 500k). A small scale factor plus an absolute threshold
-- vacuums them every few thousand changes, whatever their size.
--
-- fillfactor < 100 leaves room in each page so an UPDATE that touches no indexed column stays on the same page
-- (HOT): no index entry is written and the old version is pruned without vacuum.

-- sessions: SessionTouch updates last_seen_at (not indexed) on authenticated cookie requests -> HOT with free space;
-- every login inserts, retention deletes expired rows daily.
ALTER TABLE core.sessions SET (fillfactor = 80,
  autovacuum_vacuum_scale_factor = 0.02, autovacuum_vacuum_threshold = 1000,
  autovacuum_analyze_scale_factor = 0.05);

-- idempotency_keys: insert (in_progress) -> update (done, response body) -> delete 24 h after expiry; the status
-- update is not on an indexed column.
ALTER TABLE core.idempotency_keys SET (fillfactor = 85,
  autovacuum_vacuum_scale_factor = 0.02, autovacuum_vacuum_threshold = 1000,
  autovacuum_analyze_scale_factor = 0.05);

-- jobs: every job is updated 3-6 times (claim, lease heartbeat every lease/3, progress, finish); status and
-- lease_until are indexed (claim/lease partial indexes), so those updates are not HOT, progress updates are.
-- Finished jobs are deleted after 30 days. The claim query (status='queued' partial index) must not walk dead rows.
ALTER TABLE core.jobs SET (fillfactor = 85,
  autovacuum_vacuum_scale_factor = 0.02, autovacuum_vacuum_threshold = 500,
  autovacuum_analyze_scale_factor = 0.02, autovacuum_analyze_threshold = 500);

-- outbox_events: append, then deleted after 30 days; vacuum after the daily retention delete, not 20% later.
ALTER TABLE core.outbox_events SET (
  autovacuum_vacuum_scale_factor = 0.05, autovacuum_vacuum_threshold = 1000,
  autovacuum_vacuum_insert_scale_factor = 0.05);

-- event_deliveries: insert pending -> running -> delivered/retry (status is in the partial due/running indexes, so
-- the claim path reads those small indexes; they bloat quickly without frequent vacuum).
ALTER TABLE core.event_deliveries SET (fillfactor = 80,
  autovacuum_vacuum_scale_factor = 0.02, autovacuum_vacuum_threshold = 500,
  autovacuum_analyze_scale_factor = 0.05);

-- auth_throttle: an upsert per login attempt per (scope, key); rows are small and rewritten constantly.
ALTER TABLE core.auth_throttle SET (fillfactor = 70,
  autovacuum_vacuum_scale_factor = 0.02, autovacuum_vacuum_threshold = 500);

-- rate_limits (Q2 owns the cleanup job): an upsert per limited request (PG limiter, bulk-read counter on every list).
ALTER TABLE core.rate_limits SET (fillfactor = 70,
  autovacuum_vacuum_scale_factor = 0.02, autovacuum_vacuum_threshold = 500);

-- notifications: insert, mark read (is_read is in the unread partial index: not HOT), deleted after 90 days.
ALTER TABLE core.notifications SET (fillfactor = 90,
  autovacuum_vacuum_scale_factor = 0.05, autovacuum_vacuum_threshold = 1000,
  autovacuum_analyze_scale_factor = 0.05);

-- audit_chain_head: ONE row updated by every audited write under tamper_evidence=hash_chain (HOT, pruned in page).
-- Vacuum it as soon as anything is dead so the row's version chain stays short for LockChainHead.
ALTER TABLE core.audit_chain_head SET (fillfactor = 50,
  autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 1000);

-- login_events: append-only (deleted after 90 days, Q1): insert-triggered vacuum keeps the visibility map current.
ALTER TABLE core.login_events SET (autovacuum_vacuum_insert_scale_factor = 0.05);

-- audit partitions: append-only. An insert-triggered vacuum every ~2% of new rows keeps the visibility map current,
-- so the include_total count and filtered counts run as index-only scans instead of heap scans. Storage parameters
-- are per partition (a partitioned parent has none); `webkit partitions` creates new ones with the same settings.
-- +goose StatementBegin
DO $$
DECLARE r record;
BEGIN
  FOR r IN SELECT c.relname FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_class p ON p.oid = i.inhparent
           JOIN pg_namespace n ON n.oid = p.relnamespace WHERE n.nspname = 'core' AND p.relname = 'audit_events' LOOP
    EXECUTE format('ALTER TABLE core.%I SET (autovacuum_vacuum_insert_scale_factor = 0.02, autovacuum_vacuum_insert_threshold = 10000)', r.relname);
  END LOOP;
END $$;
-- +goose StatementEnd
ALTER TABLE core.audit_pii SET (autovacuum_vacuum_insert_scale_factor = 0.02, autovacuum_vacuum_insert_threshold = 10000);

-- +goose Down
ALTER TABLE core.sessions RESET (fillfactor, autovacuum_vacuum_scale_factor, autovacuum_vacuum_threshold, autovacuum_analyze_scale_factor);
ALTER TABLE core.idempotency_keys RESET (fillfactor, autovacuum_vacuum_scale_factor, autovacuum_vacuum_threshold, autovacuum_analyze_scale_factor);
ALTER TABLE core.jobs RESET (fillfactor, autovacuum_vacuum_scale_factor, autovacuum_vacuum_threshold, autovacuum_analyze_scale_factor, autovacuum_analyze_threshold);
ALTER TABLE core.outbox_events RESET (autovacuum_vacuum_scale_factor, autovacuum_vacuum_threshold, autovacuum_vacuum_insert_scale_factor);
ALTER TABLE core.event_deliveries RESET (fillfactor, autovacuum_vacuum_scale_factor, autovacuum_vacuum_threshold, autovacuum_analyze_scale_factor);
ALTER TABLE core.auth_throttle RESET (fillfactor, autovacuum_vacuum_scale_factor, autovacuum_vacuum_threshold);
ALTER TABLE core.rate_limits RESET (fillfactor, autovacuum_vacuum_scale_factor, autovacuum_vacuum_threshold);
ALTER TABLE core.notifications RESET (fillfactor, autovacuum_vacuum_scale_factor, autovacuum_vacuum_threshold, autovacuum_analyze_scale_factor);
ALTER TABLE core.audit_chain_head RESET (fillfactor, autovacuum_vacuum_scale_factor, autovacuum_vacuum_threshold);
ALTER TABLE core.login_events RESET (autovacuum_vacuum_insert_scale_factor);
ALTER TABLE core.audit_pii RESET (autovacuum_vacuum_insert_scale_factor, autovacuum_vacuum_insert_threshold);
